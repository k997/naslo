//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class TrashBatchSubmitRequestItemsInner {
  /// Returns a new [TrashBatchSubmitRequestItemsInner] instance.
  TrashBatchSubmitRequestItemsInner({
    required this.path,
  });

  /// 根内相对路径(文件或目录树)
  String path;

  @override
  bool operator ==(Object other) => identical(this, other) || other is TrashBatchSubmitRequestItemsInner &&
    other.path == path;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (path.hashCode);

  @override
  String toString() => 'TrashBatchSubmitRequestItemsInner[path=$path]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'path'] = this.path;
    return json;
  }

  /// Returns a new [TrashBatchSubmitRequestItemsInner] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static TrashBatchSubmitRequestItemsInner? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'path'), 'Required key "TrashBatchSubmitRequestItemsInner[path]" is missing from JSON.');
        assert(json[r'path'] != null, 'Required key "TrashBatchSubmitRequestItemsInner[path]" has a null value in JSON.');
        return true;
      }());

      return TrashBatchSubmitRequestItemsInner(
        path: mapValueOfType<String>(json, r'path')!,
      );
    }
    return null;
  }

  static List<TrashBatchSubmitRequestItemsInner> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <TrashBatchSubmitRequestItemsInner>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = TrashBatchSubmitRequestItemsInner.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, TrashBatchSubmitRequestItemsInner> mapFromJson(dynamic json) {
    final map = <String, TrashBatchSubmitRequestItemsInner>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = TrashBatchSubmitRequestItemsInner.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of TrashBatchSubmitRequestItemsInner-objects as value to a dart map
  static Map<String, List<TrashBatchSubmitRequestItemsInner>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<TrashBatchSubmitRequestItemsInner>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = TrashBatchSubmitRequestItemsInner.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'path',
  };
}
