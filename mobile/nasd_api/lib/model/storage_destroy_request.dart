//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class StorageDestroyRequest {
  /// Returns a new [StorageDestroyRequest] instance.
  StorageDestroyRequest({
    required this.anchor,
    required this.confirm,
  });

  /// destroy-plan 回执的决策锚
  String anchor;

  /// 必须 true;false 时 typed 428 零效应
  bool confirm;

  @override
  bool operator ==(Object other) => identical(this, other) || other is StorageDestroyRequest &&
    other.anchor == anchor &&
    other.confirm == confirm;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (anchor.hashCode) +
    (confirm.hashCode);

  @override
  String toString() => 'StorageDestroyRequest[anchor=$anchor, confirm=$confirm]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'anchor'] = this.anchor;
      json[r'confirm'] = this.confirm;
    return json;
  }

  /// Returns a new [StorageDestroyRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static StorageDestroyRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'anchor'), 'Required key "StorageDestroyRequest[anchor]" is missing from JSON.');
        assert(json[r'anchor'] != null, 'Required key "StorageDestroyRequest[anchor]" has a null value in JSON.');
        assert(json.containsKey(r'confirm'), 'Required key "StorageDestroyRequest[confirm]" is missing from JSON.');
        assert(json[r'confirm'] != null, 'Required key "StorageDestroyRequest[confirm]" has a null value in JSON.');
        return true;
      }());

      return StorageDestroyRequest(
        anchor: mapValueOfType<String>(json, r'anchor')!,
        confirm: mapValueOfType<bool>(json, r'confirm')!,
      );
    }
    return null;
  }

  static List<StorageDestroyRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <StorageDestroyRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = StorageDestroyRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, StorageDestroyRequest> mapFromJson(dynamic json) {
    final map = <String, StorageDestroyRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = StorageDestroyRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of StorageDestroyRequest-objects as value to a dart map
  static Map<String, List<StorageDestroyRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<StorageDestroyRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = StorageDestroyRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'anchor',
    'confirm',
  };
}
