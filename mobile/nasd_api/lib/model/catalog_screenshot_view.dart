//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class CatalogScreenshotView {
  /// Returns a new [CatalogScreenshotView] instance.
  CatalogScreenshotView({
    required this.url,
    this.alt,
  });

  String url;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? alt;

  @override
  bool operator ==(Object other) => identical(this, other) || other is CatalogScreenshotView &&
    other.url == url &&
    other.alt == alt;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (url.hashCode) +
    (alt == null ? 0 : alt!.hashCode);

  @override
  String toString() => 'CatalogScreenshotView[url=$url, alt=$alt]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'url'] = this.url;
    if (this.alt != null) {
      json[r'alt'] = this.alt;
    } else {
      json[r'alt'] = null;
    }
    return json;
  }

  /// Returns a new [CatalogScreenshotView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static CatalogScreenshotView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'url'), 'Required key "CatalogScreenshotView[url]" is missing from JSON.');
        assert(json[r'url'] != null, 'Required key "CatalogScreenshotView[url]" has a null value in JSON.');
        return true;
      }());

      return CatalogScreenshotView(
        url: mapValueOfType<String>(json, r'url')!,
        alt: mapValueOfType<String>(json, r'alt'),
      );
    }
    return null;
  }

  static List<CatalogScreenshotView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <CatalogScreenshotView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = CatalogScreenshotView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, CatalogScreenshotView> mapFromJson(dynamic json) {
    final map = <String, CatalogScreenshotView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = CatalogScreenshotView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of CatalogScreenshotView-objects as value to a dart map
  static Map<String, List<CatalogScreenshotView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<CatalogScreenshotView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = CatalogScreenshotView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'url',
  };
}
