//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class CatalogInstallResponse {
  /// Returns a new [CatalogInstallResponse] instance.
  CatalogInstallResponse({
    required this.app,
    required this.sourceKind,
    this.entry,
    this.entryUrl,
    this.compose,
  });

  CatalogAppView app;

  String sourceKind;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  CatalogEntryPointView? entry;

  /// 由请求 host 组装;无入口声明省略
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? entryUrl;

  /// 安装结果的 compose 投影(端口/卷进展示面;解析失败如实省略,安装结局以 app 记录为准)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  AppComposeView? compose;

  @override
  bool operator ==(Object other) => identical(this, other) || other is CatalogInstallResponse &&
    other.app == app &&
    other.sourceKind == sourceKind &&
    other.entry == entry &&
    other.entryUrl == entryUrl &&
    other.compose == compose;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (app.hashCode) +
    (sourceKind.hashCode) +
    (entry == null ? 0 : entry!.hashCode) +
    (entryUrl == null ? 0 : entryUrl!.hashCode) +
    (compose == null ? 0 : compose!.hashCode);

  @override
  String toString() => 'CatalogInstallResponse[app=$app, sourceKind=$sourceKind, entry=$entry, entryUrl=$entryUrl, compose=$compose]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'app'] = this.app;
      json[r'sourceKind'] = this.sourceKind;
    if (this.entry != null) {
      json[r'entry'] = this.entry;
    } else {
      json[r'entry'] = null;
    }
    if (this.entryUrl != null) {
      json[r'entryUrl'] = this.entryUrl;
    } else {
      json[r'entryUrl'] = null;
    }
    if (this.compose != null) {
      json[r'compose'] = this.compose;
    } else {
      json[r'compose'] = null;
    }
    return json;
  }

  /// Returns a new [CatalogInstallResponse] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static CatalogInstallResponse? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'app'), 'Required key "CatalogInstallResponse[app]" is missing from JSON.');
        assert(json[r'app'] != null, 'Required key "CatalogInstallResponse[app]" has a null value in JSON.');
        assert(json.containsKey(r'sourceKind'), 'Required key "CatalogInstallResponse[sourceKind]" is missing from JSON.');
        assert(json[r'sourceKind'] != null, 'Required key "CatalogInstallResponse[sourceKind]" has a null value in JSON.');
        return true;
      }());

      return CatalogInstallResponse(
        app: CatalogAppView.fromJson(json[r'app'])!,
        sourceKind: mapValueOfType<String>(json, r'sourceKind')!,
        entry: CatalogEntryPointView.fromJson(json[r'entry']),
        entryUrl: mapValueOfType<String>(json, r'entryUrl'),
        compose: AppComposeView.fromJson(json[r'compose']),
      );
    }
    return null;
  }

  static List<CatalogInstallResponse> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <CatalogInstallResponse>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = CatalogInstallResponse.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, CatalogInstallResponse> mapFromJson(dynamic json) {
    final map = <String, CatalogInstallResponse>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = CatalogInstallResponse.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of CatalogInstallResponse-objects as value to a dart map
  static Map<String, List<CatalogInstallResponse>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<CatalogInstallResponse>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = CatalogInstallResponse.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'app',
    'sourceKind',
  };
}
