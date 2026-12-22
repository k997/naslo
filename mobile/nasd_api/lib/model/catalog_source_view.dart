//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class CatalogSourceView {
  /// Returns a new [CatalogSourceView] instance.
  CatalogSourceView({
    required this.uid,
    required this.name,
    required this.kind,
    required this.url,
    required this.createdAt,
  });

  String uid;

  String name;

  /// 来源标注(provenance),非认证等级(§7 不发明 Verified/Community)
  String kind;

  String url;

  String createdAt;

  @override
  bool operator ==(Object other) => identical(this, other) || other is CatalogSourceView &&
    other.uid == uid &&
    other.name == name &&
    other.kind == kind &&
    other.url == url &&
    other.createdAt == createdAt;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (uid.hashCode) +
    (name.hashCode) +
    (kind.hashCode) +
    (url.hashCode) +
    (createdAt.hashCode);

  @override
  String toString() => 'CatalogSourceView[uid=$uid, name=$name, kind=$kind, url=$url, createdAt=$createdAt]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'uid'] = this.uid;
      json[r'name'] = this.name;
      json[r'kind'] = this.kind;
      json[r'url'] = this.url;
      json[r'createdAt'] = this.createdAt;
    return json;
  }

  /// Returns a new [CatalogSourceView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static CatalogSourceView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'uid'), 'Required key "CatalogSourceView[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "CatalogSourceView[uid]" has a null value in JSON.');
        assert(json.containsKey(r'name'), 'Required key "CatalogSourceView[name]" is missing from JSON.');
        assert(json[r'name'] != null, 'Required key "CatalogSourceView[name]" has a null value in JSON.');
        assert(json.containsKey(r'kind'), 'Required key "CatalogSourceView[kind]" is missing from JSON.');
        assert(json[r'kind'] != null, 'Required key "CatalogSourceView[kind]" has a null value in JSON.');
        assert(json.containsKey(r'url'), 'Required key "CatalogSourceView[url]" is missing from JSON.');
        assert(json[r'url'] != null, 'Required key "CatalogSourceView[url]" has a null value in JSON.');
        assert(json.containsKey(r'createdAt'), 'Required key "CatalogSourceView[createdAt]" is missing from JSON.');
        assert(json[r'createdAt'] != null, 'Required key "CatalogSourceView[createdAt]" has a null value in JSON.');
        return true;
      }());

      return CatalogSourceView(
        uid: mapValueOfType<String>(json, r'uid')!,
        name: mapValueOfType<String>(json, r'name')!,
        kind: mapValueOfType<String>(json, r'kind')!,
        url: mapValueOfType<String>(json, r'url')!,
        createdAt: mapValueOfType<String>(json, r'createdAt')!,
      );
    }
    return null;
  }

  static List<CatalogSourceView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <CatalogSourceView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = CatalogSourceView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, CatalogSourceView> mapFromJson(dynamic json) {
    final map = <String, CatalogSourceView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = CatalogSourceView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of CatalogSourceView-objects as value to a dart map
  static Map<String, List<CatalogSourceView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<CatalogSourceView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = CatalogSourceView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'uid',
    'name',
    'kind',
    'url',
    'createdAt',
  };
}
