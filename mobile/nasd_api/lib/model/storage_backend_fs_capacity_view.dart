//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class StorageBackendFSCapacityView {
  /// Returns a new [StorageBackendFSCapacityView] instance.
  StorageBackendFSCapacityView({
    required this.fsUuid,
    this.spaceUids = const [],
    required this.bytesTotal,
    required this.observed,
  });

  String fsUuid;

  List<String> spaceUids;

  /// 代表设备容量(扫描台账);observed=false 时无观察事实
  int bytesTotal;

  /// 扫描台账是否携带该 fs_uuid 的设备;false = 看不全
  bool observed;

  @override
  bool operator ==(Object other) => identical(this, other) || other is StorageBackendFSCapacityView &&
    other.fsUuid == fsUuid &&
    _deepEquality.equals(other.spaceUids, spaceUids) &&
    other.bytesTotal == bytesTotal &&
    other.observed == observed;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (fsUuid.hashCode) +
    (spaceUids.hashCode) +
    (bytesTotal.hashCode) +
    (observed.hashCode);

  @override
  String toString() => 'StorageBackendFSCapacityView[fsUuid=$fsUuid, spaceUids=$spaceUids, bytesTotal=$bytesTotal, observed=$observed]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'fsUuid'] = this.fsUuid;
      json[r'spaceUids'] = this.spaceUids;
      json[r'bytesTotal'] = this.bytesTotal;
      json[r'observed'] = this.observed;
    return json;
  }

  /// Returns a new [StorageBackendFSCapacityView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static StorageBackendFSCapacityView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'fsUuid'), 'Required key "StorageBackendFSCapacityView[fsUuid]" is missing from JSON.');
        assert(json[r'fsUuid'] != null, 'Required key "StorageBackendFSCapacityView[fsUuid]" has a null value in JSON.');
        assert(json.containsKey(r'spaceUids'), 'Required key "StorageBackendFSCapacityView[spaceUids]" is missing from JSON.');
        assert(json[r'spaceUids'] != null, 'Required key "StorageBackendFSCapacityView[spaceUids]" has a null value in JSON.');
        assert(json.containsKey(r'bytesTotal'), 'Required key "StorageBackendFSCapacityView[bytesTotal]" is missing from JSON.');
        assert(json[r'bytesTotal'] != null, 'Required key "StorageBackendFSCapacityView[bytesTotal]" has a null value in JSON.');
        assert(json.containsKey(r'observed'), 'Required key "StorageBackendFSCapacityView[observed]" is missing from JSON.');
        assert(json[r'observed'] != null, 'Required key "StorageBackendFSCapacityView[observed]" has a null value in JSON.');
        return true;
      }());

      return StorageBackendFSCapacityView(
        fsUuid: mapValueOfType<String>(json, r'fsUuid')!,
        spaceUids: json[r'spaceUids'] is Iterable
            ? (json[r'spaceUids'] as Iterable).cast<String>().toList(growable: false)
            : const [],
        bytesTotal: mapValueOfType<int>(json, r'bytesTotal')!,
        observed: mapValueOfType<bool>(json, r'observed')!,
      );
    }
    return null;
  }

  static List<StorageBackendFSCapacityView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <StorageBackendFSCapacityView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = StorageBackendFSCapacityView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, StorageBackendFSCapacityView> mapFromJson(dynamic json) {
    final map = <String, StorageBackendFSCapacityView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = StorageBackendFSCapacityView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of StorageBackendFSCapacityView-objects as value to a dart map
  static Map<String, List<StorageBackendFSCapacityView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<StorageBackendFSCapacityView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = StorageBackendFSCapacityView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'fsUuid',
    'spaceUids',
    'bytesTotal',
    'observed',
  };
}
