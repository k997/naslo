//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class ObjectRestoreSubmitView {
  /// Returns a new [ObjectRestoreSubmitView] instance.
  ObjectRestoreSubmitView({
    required this.operation,
    required this.preview,
  });

  /// 两来源同形状的操作行
  BackupOperationView operation;

  ObjectRestorePreviewView preview;

  @override
  bool operator ==(Object other) => identical(this, other) || other is ObjectRestoreSubmitView &&
    other.operation == operation &&
    other.preview == preview;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (operation.hashCode) +
    (preview.hashCode);

  @override
  String toString() => 'ObjectRestoreSubmitView[operation=$operation, preview=$preview]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'operation'] = this.operation;
      json[r'preview'] = this.preview;
    return json;
  }

  /// Returns a new [ObjectRestoreSubmitView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static ObjectRestoreSubmitView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'operation'), 'Required key "ObjectRestoreSubmitView[operation]" is missing from JSON.');
        assert(json[r'operation'] != null, 'Required key "ObjectRestoreSubmitView[operation]" has a null value in JSON.');
        assert(json.containsKey(r'preview'), 'Required key "ObjectRestoreSubmitView[preview]" is missing from JSON.');
        assert(json[r'preview'] != null, 'Required key "ObjectRestoreSubmitView[preview]" has a null value in JSON.');
        return true;
      }());

      return ObjectRestoreSubmitView(
        operation: BackupOperationView.fromJson(json[r'operation'])!,
        preview: ObjectRestorePreviewView.fromJson(json[r'preview'])!,
      );
    }
    return null;
  }

  static List<ObjectRestoreSubmitView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <ObjectRestoreSubmitView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = ObjectRestoreSubmitView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, ObjectRestoreSubmitView> mapFromJson(dynamic json) {
    final map = <String, ObjectRestoreSubmitView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = ObjectRestoreSubmitView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of ObjectRestoreSubmitView-objects as value to a dart map
  static Map<String, List<ObjectRestoreSubmitView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<ObjectRestoreSubmitView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = ObjectRestoreSubmitView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'operation',
    'preview',
  };
}
