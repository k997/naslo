//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class CatalogEntryPointView {
  /// Returns a new [CatalogEntryPointView] instance.
  CatalogEntryPointView({
    required this.scheme,
    required this.port,
    required this.path,
  });

  String scheme;

  int port;

  String path;

  @override
  bool operator ==(Object other) => identical(this, other) || other is CatalogEntryPointView &&
    other.scheme == scheme &&
    other.port == port &&
    other.path == path;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (scheme.hashCode) +
    (port.hashCode) +
    (path.hashCode);

  @override
  String toString() => 'CatalogEntryPointView[scheme=$scheme, port=$port, path=$path]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'scheme'] = this.scheme;
      json[r'port'] = this.port;
      json[r'path'] = this.path;
    return json;
  }

  /// Returns a new [CatalogEntryPointView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static CatalogEntryPointView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'scheme'), 'Required key "CatalogEntryPointView[scheme]" is missing from JSON.');
        assert(json[r'scheme'] != null, 'Required key "CatalogEntryPointView[scheme]" has a null value in JSON.');
        assert(json.containsKey(r'port'), 'Required key "CatalogEntryPointView[port]" is missing from JSON.');
        assert(json[r'port'] != null, 'Required key "CatalogEntryPointView[port]" has a null value in JSON.');
        assert(json.containsKey(r'path'), 'Required key "CatalogEntryPointView[path]" is missing from JSON.');
        assert(json[r'path'] != null, 'Required key "CatalogEntryPointView[path]" has a null value in JSON.');
        return true;
      }());

      return CatalogEntryPointView(
        scheme: mapValueOfType<String>(json, r'scheme')!,
        port: mapValueOfType<int>(json, r'port')!,
        path: mapValueOfType<String>(json, r'path')!,
      );
    }
    return null;
  }

  static List<CatalogEntryPointView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <CatalogEntryPointView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = CatalogEntryPointView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, CatalogEntryPointView> mapFromJson(dynamic json) {
    final map = <String, CatalogEntryPointView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = CatalogEntryPointView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of CatalogEntryPointView-objects as value to a dart map
  static Map<String, List<CatalogEntryPointView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<CatalogEntryPointView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = CatalogEntryPointView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'scheme',
    'port',
    'path',
  };
}
