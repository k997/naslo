//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class StorageInitSpaceView {
  /// Returns a new [StorageInitSpaceView] instance.
  StorageInitSpaceView({
    required this.spaceUid,
    required this.name,
    required this.mountPoint,
    required this.mountState,
  });

  String spaceUid;

  String name;

  String mountPoint;

  /// PENDING/APPLIED(fstab 台账)或 MOUNTED(ZFS 数据集挂载结算
  String mountState;

  @override
  bool operator ==(Object other) => identical(this, other) || other is StorageInitSpaceView &&
    other.spaceUid == spaceUid &&
    other.name == name &&
    other.mountPoint == mountPoint &&
    other.mountState == mountState;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (spaceUid.hashCode) +
    (name.hashCode) +
    (mountPoint.hashCode) +
    (mountState.hashCode);

  @override
  String toString() => 'StorageInitSpaceView[spaceUid=$spaceUid, name=$name, mountPoint=$mountPoint, mountState=$mountState]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'spaceUid'] = this.spaceUid;
      json[r'name'] = this.name;
      json[r'mountPoint'] = this.mountPoint;
      json[r'mountState'] = this.mountState;
    return json;
  }

  /// Returns a new [StorageInitSpaceView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static StorageInitSpaceView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'spaceUid'), 'Required key "StorageInitSpaceView[spaceUid]" is missing from JSON.');
        assert(json[r'spaceUid'] != null, 'Required key "StorageInitSpaceView[spaceUid]" has a null value in JSON.');
        assert(json.containsKey(r'name'), 'Required key "StorageInitSpaceView[name]" is missing from JSON.');
        assert(json[r'name'] != null, 'Required key "StorageInitSpaceView[name]" has a null value in JSON.');
        assert(json.containsKey(r'mountPoint'), 'Required key "StorageInitSpaceView[mountPoint]" is missing from JSON.');
        assert(json[r'mountPoint'] != null, 'Required key "StorageInitSpaceView[mountPoint]" has a null value in JSON.');
        assert(json.containsKey(r'mountState'), 'Required key "StorageInitSpaceView[mountState]" is missing from JSON.');
        assert(json[r'mountState'] != null, 'Required key "StorageInitSpaceView[mountState]" has a null value in JSON.');
        return true;
      }());

      return StorageInitSpaceView(
        spaceUid: mapValueOfType<String>(json, r'spaceUid')!,
        name: mapValueOfType<String>(json, r'name')!,
        mountPoint: mapValueOfType<String>(json, r'mountPoint')!,
        mountState: mapValueOfType<String>(json, r'mountState')!,
      );
    }
    return null;
  }

  static List<StorageInitSpaceView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <StorageInitSpaceView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = StorageInitSpaceView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, StorageInitSpaceView> mapFromJson(dynamic json) {
    final map = <String, StorageInitSpaceView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = StorageInitSpaceView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of StorageInitSpaceView-objects as value to a dart map
  static Map<String, List<StorageInitSpaceView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<StorageInitSpaceView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = StorageInitSpaceView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'spaceUid',
    'name',
    'mountPoint',
    'mountState',
  };
}
