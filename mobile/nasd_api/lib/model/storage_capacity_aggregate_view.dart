//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class StorageCapacityAggregateView {
  /// Returns a new [StorageCapacityAggregateView] instance.
  StorageCapacityAggregateView({
    required this.backendFsCount,
    this.groups = const [],
    required this.totalBytes,
    required this.unobservedFs,
    required this.unboundSpaces,
  });

  int backendFsCount;

  List<StorageBackendFSCapacityView> groups;

  /// 只累加 observed 组——嵌套/共享同一后端文件系统的空间不重复累加(§3.1)
  int totalBytes;

  /// 无扫描容量事实的组数(缺席不是 0)
  int unobservedFs;

  /// 无绑定行空间数(External 常态;无容量事实)
  int unboundSpaces;

  @override
  bool operator ==(Object other) => identical(this, other) || other is StorageCapacityAggregateView &&
    other.backendFsCount == backendFsCount &&
    _deepEquality.equals(other.groups, groups) &&
    other.totalBytes == totalBytes &&
    other.unobservedFs == unobservedFs &&
    other.unboundSpaces == unboundSpaces;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (backendFsCount.hashCode) +
    (groups.hashCode) +
    (totalBytes.hashCode) +
    (unobservedFs.hashCode) +
    (unboundSpaces.hashCode);

  @override
  String toString() => 'StorageCapacityAggregateView[backendFsCount=$backendFsCount, groups=$groups, totalBytes=$totalBytes, unobservedFs=$unobservedFs, unboundSpaces=$unboundSpaces]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'backendFsCount'] = this.backendFsCount;
      json[r'groups'] = this.groups;
      json[r'totalBytes'] = this.totalBytes;
      json[r'unobservedFs'] = this.unobservedFs;
      json[r'unboundSpaces'] = this.unboundSpaces;
    return json;
  }

  /// Returns a new [StorageCapacityAggregateView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static StorageCapacityAggregateView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'backendFsCount'), 'Required key "StorageCapacityAggregateView[backendFsCount]" is missing from JSON.');
        assert(json[r'backendFsCount'] != null, 'Required key "StorageCapacityAggregateView[backendFsCount]" has a null value in JSON.');
        assert(json.containsKey(r'groups'), 'Required key "StorageCapacityAggregateView[groups]" is missing from JSON.');
        assert(json[r'groups'] != null, 'Required key "StorageCapacityAggregateView[groups]" has a null value in JSON.');
        assert(json.containsKey(r'totalBytes'), 'Required key "StorageCapacityAggregateView[totalBytes]" is missing from JSON.');
        assert(json[r'totalBytes'] != null, 'Required key "StorageCapacityAggregateView[totalBytes]" has a null value in JSON.');
        assert(json.containsKey(r'unobservedFs'), 'Required key "StorageCapacityAggregateView[unobservedFs]" is missing from JSON.');
        assert(json[r'unobservedFs'] != null, 'Required key "StorageCapacityAggregateView[unobservedFs]" has a null value in JSON.');
        assert(json.containsKey(r'unboundSpaces'), 'Required key "StorageCapacityAggregateView[unboundSpaces]" is missing from JSON.');
        assert(json[r'unboundSpaces'] != null, 'Required key "StorageCapacityAggregateView[unboundSpaces]" has a null value in JSON.');
        return true;
      }());

      return StorageCapacityAggregateView(
        backendFsCount: mapValueOfType<int>(json, r'backendFsCount')!,
        groups: StorageBackendFSCapacityView.listFromJson(json[r'groups']),
        totalBytes: mapValueOfType<int>(json, r'totalBytes')!,
        unobservedFs: mapValueOfType<int>(json, r'unobservedFs')!,
        unboundSpaces: mapValueOfType<int>(json, r'unboundSpaces')!,
      );
    }
    return null;
  }

  static List<StorageCapacityAggregateView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <StorageCapacityAggregateView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = StorageCapacityAggregateView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, StorageCapacityAggregateView> mapFromJson(dynamic json) {
    final map = <String, StorageCapacityAggregateView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = StorageCapacityAggregateView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of StorageCapacityAggregateView-objects as value to a dart map
  static Map<String, List<StorageCapacityAggregateView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<StorageCapacityAggregateView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = StorageCapacityAggregateView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'backendFsCount',
    'groups',
    'totalBytes',
    'unobservedFs',
    'unboundSpaces',
  };
}
