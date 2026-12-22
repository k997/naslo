//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class BuildView {
  /// Returns a new [BuildView] instance.
  BuildView({
    required this.version,
    required this.goVersion,
    required this.goos,
    required this.goarch,
  });

  /// 构建期版本标识(与 nasd version 子命令同源)
  String version;

  String goVersion;

  String goos;

  String goarch;

  @override
  bool operator ==(Object other) => identical(this, other) || other is BuildView &&
    other.version == version &&
    other.goVersion == goVersion &&
    other.goos == goos &&
    other.goarch == goarch;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (version.hashCode) +
    (goVersion.hashCode) +
    (goos.hashCode) +
    (goarch.hashCode);

  @override
  String toString() => 'BuildView[version=$version, goVersion=$goVersion, goos=$goos, goarch=$goarch]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'version'] = this.version;
      json[r'goVersion'] = this.goVersion;
      json[r'goos'] = this.goos;
      json[r'goarch'] = this.goarch;
    return json;
  }

  /// Returns a new [BuildView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static BuildView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'version'), 'Required key "BuildView[version]" is missing from JSON.');
        assert(json[r'version'] != null, 'Required key "BuildView[version]" has a null value in JSON.');
        assert(json.containsKey(r'goVersion'), 'Required key "BuildView[goVersion]" is missing from JSON.');
        assert(json[r'goVersion'] != null, 'Required key "BuildView[goVersion]" has a null value in JSON.');
        assert(json.containsKey(r'goos'), 'Required key "BuildView[goos]" is missing from JSON.');
        assert(json[r'goos'] != null, 'Required key "BuildView[goos]" has a null value in JSON.');
        assert(json.containsKey(r'goarch'), 'Required key "BuildView[goarch]" is missing from JSON.');
        assert(json[r'goarch'] != null, 'Required key "BuildView[goarch]" has a null value in JSON.');
        return true;
      }());

      return BuildView(
        version: mapValueOfType<String>(json, r'version')!,
        goVersion: mapValueOfType<String>(json, r'goVersion')!,
        goos: mapValueOfType<String>(json, r'goos')!,
        goarch: mapValueOfType<String>(json, r'goarch')!,
      );
    }
    return null;
  }

  static List<BuildView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <BuildView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = BuildView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, BuildView> mapFromJson(dynamic json) {
    final map = <String, BuildView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = BuildView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of BuildView-objects as value to a dart map
  static Map<String, List<BuildView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<BuildView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = BuildView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'version',
    'goVersion',
    'goos',
    'goarch',
  };
}
