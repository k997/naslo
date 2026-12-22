//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SyncPreviewItem {
  /// Returns a new [SyncPreviewItem] instance.
  SyncPreviewItem({
    required this.pathKey,
    required this.action,
    this.requiresAuthorization,
  });

  String pathKey;

  /// CREATE/UPDATE/KEEP/KEPT_REMOTE/DELETE(域词逐字)
  String action;

  /// DELETE 专属——作业未授权时 true(已授权才删)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  bool? requiresAuthorization;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SyncPreviewItem &&
    other.pathKey == pathKey &&
    other.action == action &&
    other.requiresAuthorization == requiresAuthorization;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (pathKey.hashCode) +
    (action.hashCode) +
    (requiresAuthorization == null ? 0 : requiresAuthorization!.hashCode);

  @override
  String toString() => 'SyncPreviewItem[pathKey=$pathKey, action=$action, requiresAuthorization=$requiresAuthorization]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'pathKey'] = this.pathKey;
      json[r'action'] = this.action;
    if (this.requiresAuthorization != null) {
      json[r'requiresAuthorization'] = this.requiresAuthorization;
    } else {
      json[r'requiresAuthorization'] = null;
    }
    return json;
  }

  /// Returns a new [SyncPreviewItem] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SyncPreviewItem? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'pathKey'), 'Required key "SyncPreviewItem[pathKey]" is missing from JSON.');
        assert(json[r'pathKey'] != null, 'Required key "SyncPreviewItem[pathKey]" has a null value in JSON.');
        assert(json.containsKey(r'action'), 'Required key "SyncPreviewItem[action]" is missing from JSON.');
        assert(json[r'action'] != null, 'Required key "SyncPreviewItem[action]" has a null value in JSON.');
        return true;
      }());

      return SyncPreviewItem(
        pathKey: mapValueOfType<String>(json, r'pathKey')!,
        action: mapValueOfType<String>(json, r'action')!,
        requiresAuthorization: mapValueOfType<bool>(json, r'requiresAuthorization'),
      );
    }
    return null;
  }

  static List<SyncPreviewItem> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SyncPreviewItem>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SyncPreviewItem.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SyncPreviewItem> mapFromJson(dynamic json) {
    final map = <String, SyncPreviewItem>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SyncPreviewItem.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SyncPreviewItem-objects as value to a dart map
  static Map<String, List<SyncPreviewItem>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SyncPreviewItem>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SyncPreviewItem.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'pathKey',
    'action',
  };
}
