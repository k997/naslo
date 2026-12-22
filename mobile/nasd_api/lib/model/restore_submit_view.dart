//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class RestoreSubmitView {
  /// Returns a new [RestoreSubmitView] instance.
  RestoreSubmitView({
    required this.operation,
    required this.preview,
  });

  BackupOperationView operation;

  RestorePreviewView preview;

  @override
  bool operator ==(Object other) => identical(this, other) || other is RestoreSubmitView &&
    other.operation == operation &&
    other.preview == preview;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (operation.hashCode) +
    (preview.hashCode);

  @override
  String toString() => 'RestoreSubmitView[operation=$operation, preview=$preview]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'operation'] = this.operation;
      json[r'preview'] = this.preview;
    return json;
  }

  /// Returns a new [RestoreSubmitView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static RestoreSubmitView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'operation'), 'Required key "RestoreSubmitView[operation]" is missing from JSON.');
        assert(json[r'operation'] != null, 'Required key "RestoreSubmitView[operation]" has a null value in JSON.');
        assert(json.containsKey(r'preview'), 'Required key "RestoreSubmitView[preview]" is missing from JSON.');
        assert(json[r'preview'] != null, 'Required key "RestoreSubmitView[preview]" has a null value in JSON.');
        return true;
      }());

      return RestoreSubmitView(
        operation: BackupOperationView.fromJson(json[r'operation'])!,
        preview: RestorePreviewView.fromJson(json[r'preview'])!,
      );
    }
    return null;
  }

  static List<RestoreSubmitView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <RestoreSubmitView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = RestoreSubmitView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, RestoreSubmitView> mapFromJson(dynamic json) {
    final map = <String, RestoreSubmitView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = RestoreSubmitView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of RestoreSubmitView-objects as value to a dart map
  static Map<String, List<RestoreSubmitView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<RestoreSubmitView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = RestoreSubmitView.listFromJson(entry.value, growable: growable,);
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
