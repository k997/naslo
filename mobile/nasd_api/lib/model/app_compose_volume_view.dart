//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class AppComposeVolumeView {
  /// Returns a new [AppComposeVolumeView] instance.
  AppComposeVolumeView({
    required this.kind,
    this.source_,
    required this.target,
    this.readOnly,
  });

  /// compose 词(bind/volume/tmpfs/npipe/cluster)
  String kind;

  /// bind 的解析后绝对宿主路径;named volume 是卷名
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? source_;

  String target;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  bool? readOnly;

  @override
  bool operator ==(Object other) => identical(this, other) || other is AppComposeVolumeView &&
    other.kind == kind &&
    other.source_ == source_ &&
    other.target == target &&
    other.readOnly == readOnly;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (kind.hashCode) +
    (source_ == null ? 0 : source_!.hashCode) +
    (target.hashCode) +
    (readOnly == null ? 0 : readOnly!.hashCode);

  @override
  String toString() => 'AppComposeVolumeView[kind=$kind, source_=$source_, target=$target, readOnly=$readOnly]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'kind'] = this.kind;
    if (this.source_ != null) {
      json[r'source'] = this.source_;
    } else {
      json[r'source'] = null;
    }
      json[r'target'] = this.target;
    if (this.readOnly != null) {
      json[r'readOnly'] = this.readOnly;
    } else {
      json[r'readOnly'] = null;
    }
    return json;
  }

  /// Returns a new [AppComposeVolumeView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static AppComposeVolumeView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'kind'), 'Required key "AppComposeVolumeView[kind]" is missing from JSON.');
        assert(json[r'kind'] != null, 'Required key "AppComposeVolumeView[kind]" has a null value in JSON.');
        assert(json.containsKey(r'target'), 'Required key "AppComposeVolumeView[target]" is missing from JSON.');
        assert(json[r'target'] != null, 'Required key "AppComposeVolumeView[target]" has a null value in JSON.');
        return true;
      }());

      return AppComposeVolumeView(
        kind: mapValueOfType<String>(json, r'kind')!,
        source_: mapValueOfType<String>(json, r'source'),
        target: mapValueOfType<String>(json, r'target')!,
        readOnly: mapValueOfType<bool>(json, r'readOnly'),
      );
    }
    return null;
  }

  static List<AppComposeVolumeView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <AppComposeVolumeView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = AppComposeVolumeView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, AppComposeVolumeView> mapFromJson(dynamic json) {
    final map = <String, AppComposeVolumeView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = AppComposeVolumeView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of AppComposeVolumeView-objects as value to a dart map
  static Map<String, List<AppComposeVolumeView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<AppComposeVolumeView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = AppComposeVolumeView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'kind',
    'target',
  };
}
