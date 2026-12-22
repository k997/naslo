//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class ExternalRestoreSubmitView {
  /// Returns a new [ExternalRestoreSubmitView] instance.
  ExternalRestoreSubmitView({
    required this.operation,
    required this.preview,
  });

  BackupOperationView operation;

  ExternalRestorePreviewView preview;

  @override
  bool operator ==(Object other) => identical(this, other) || other is ExternalRestoreSubmitView &&
    other.operation == operation &&
    other.preview == preview;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (operation.hashCode) +
    (preview.hashCode);

  @override
  String toString() => 'ExternalRestoreSubmitView[operation=$operation, preview=$preview]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'operation'] = this.operation;
      json[r'preview'] = this.preview;
    return json;
  }

  /// Returns a new [ExternalRestoreSubmitView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static ExternalRestoreSubmitView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'operation'), 'Required key "ExternalRestoreSubmitView[operation]" is missing from JSON.');
        assert(json[r'operation'] != null, 'Required key "ExternalRestoreSubmitView[operation]" has a null value in JSON.');
        assert(json.containsKey(r'preview'), 'Required key "ExternalRestoreSubmitView[preview]" is missing from JSON.');
        assert(json[r'preview'] != null, 'Required key "ExternalRestoreSubmitView[preview]" has a null value in JSON.');
        return true;
      }());

      return ExternalRestoreSubmitView(
        operation: BackupOperationView.fromJson(json[r'operation'])!,
        preview: ExternalRestorePreviewView.fromJson(json[r'preview'])!,
      );
    }
    return null;
  }

  static List<ExternalRestoreSubmitView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <ExternalRestoreSubmitView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = ExternalRestoreSubmitView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, ExternalRestoreSubmitView> mapFromJson(dynamic json) {
    final map = <String, ExternalRestoreSubmitView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = ExternalRestoreSubmitView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of ExternalRestoreSubmitView-objects as value to a dart map
  static Map<String, List<ExternalRestoreSubmitView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<ExternalRestoreSubmitView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = ExternalRestoreSubmitView.listFromJson(entry.value, growable: growable,);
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
