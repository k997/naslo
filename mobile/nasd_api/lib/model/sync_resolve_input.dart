//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SyncResolveInput {
  /// Returns a new [SyncResolveInput] instance.
  SyncResolveInput({
    this.selections = const [],
  });

  List<SyncConflictSelection> selections;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SyncResolveInput &&
    _deepEquality.equals(other.selections, selections);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (selections.hashCode);

  @override
  String toString() => 'SyncResolveInput[selections=$selections]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'selections'] = this.selections;
    return json;
  }

  /// Returns a new [SyncResolveInput] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SyncResolveInput? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'selections'), 'Required key "SyncResolveInput[selections]" is missing from JSON.');
        assert(json[r'selections'] != null, 'Required key "SyncResolveInput[selections]" has a null value in JSON.');
        return true;
      }());

      return SyncResolveInput(
        selections: SyncConflictSelection.listFromJson(json[r'selections']),
      );
    }
    return null;
  }

  static List<SyncResolveInput> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SyncResolveInput>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SyncResolveInput.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SyncResolveInput> mapFromJson(dynamic json) {
    final map = <String, SyncResolveInput>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SyncResolveInput.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SyncResolveInput-objects as value to a dart map
  static Map<String, List<SyncResolveInput>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SyncResolveInput>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SyncResolveInput.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'selections',
  };
}
