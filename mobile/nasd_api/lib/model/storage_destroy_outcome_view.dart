//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class StorageDestroyOutcomeView {
  /// Returns a new [StorageDestroyOutcomeView] instance.
  StorageDestroyOutcomeView({
    required this.spaceUid,
    required this.name,
    required this.management,
    required this.deviceRef,
    required this.cleared,
    required this.clearedFsUuid,
    required this.deviceMajorMinor,
  });

  String spaceUid;

  String name;

  /// 重读台账行(销毁后 External)
  String management;

  /// 效应收据设备引用(/dev/block/<major:minor>
  String deviceRef;

  /// 效应收据的签名缺席确认(blkid 读回认账)
  bool cleared;

  /// 被效应收据与效应后重观察双面证明不在盘上的文件系统身份
  String clearedFsUuid;

  String deviceMajorMinor;

  @override
  bool operator ==(Object other) => identical(this, other) || other is StorageDestroyOutcomeView &&
    other.spaceUid == spaceUid &&
    other.name == name &&
    other.management == management &&
    other.deviceRef == deviceRef &&
    other.cleared == cleared &&
    other.clearedFsUuid == clearedFsUuid &&
    other.deviceMajorMinor == deviceMajorMinor;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (spaceUid.hashCode) +
    (name.hashCode) +
    (management.hashCode) +
    (deviceRef.hashCode) +
    (cleared.hashCode) +
    (clearedFsUuid.hashCode) +
    (deviceMajorMinor.hashCode);

  @override
  String toString() => 'StorageDestroyOutcomeView[spaceUid=$spaceUid, name=$name, management=$management, deviceRef=$deviceRef, cleared=$cleared, clearedFsUuid=$clearedFsUuid, deviceMajorMinor=$deviceMajorMinor]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'spaceUid'] = this.spaceUid;
      json[r'name'] = this.name;
      json[r'management'] = this.management;
      json[r'deviceRef'] = this.deviceRef;
      json[r'cleared'] = this.cleared;
      json[r'clearedFsUuid'] = this.clearedFsUuid;
      json[r'deviceMajorMinor'] = this.deviceMajorMinor;
    return json;
  }

  /// Returns a new [StorageDestroyOutcomeView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static StorageDestroyOutcomeView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'spaceUid'), 'Required key "StorageDestroyOutcomeView[spaceUid]" is missing from JSON.');
        assert(json[r'spaceUid'] != null, 'Required key "StorageDestroyOutcomeView[spaceUid]" has a null value in JSON.');
        assert(json.containsKey(r'name'), 'Required key "StorageDestroyOutcomeView[name]" is missing from JSON.');
        assert(json[r'name'] != null, 'Required key "StorageDestroyOutcomeView[name]" has a null value in JSON.');
        assert(json.containsKey(r'management'), 'Required key "StorageDestroyOutcomeView[management]" is missing from JSON.');
        assert(json[r'management'] != null, 'Required key "StorageDestroyOutcomeView[management]" has a null value in JSON.');
        assert(json.containsKey(r'deviceRef'), 'Required key "StorageDestroyOutcomeView[deviceRef]" is missing from JSON.');
        assert(json[r'deviceRef'] != null, 'Required key "StorageDestroyOutcomeView[deviceRef]" has a null value in JSON.');
        assert(json.containsKey(r'cleared'), 'Required key "StorageDestroyOutcomeView[cleared]" is missing from JSON.');
        assert(json[r'cleared'] != null, 'Required key "StorageDestroyOutcomeView[cleared]" has a null value in JSON.');
        assert(json.containsKey(r'clearedFsUuid'), 'Required key "StorageDestroyOutcomeView[clearedFsUuid]" is missing from JSON.');
        assert(json[r'clearedFsUuid'] != null, 'Required key "StorageDestroyOutcomeView[clearedFsUuid]" has a null value in JSON.');
        assert(json.containsKey(r'deviceMajorMinor'), 'Required key "StorageDestroyOutcomeView[deviceMajorMinor]" is missing from JSON.');
        assert(json[r'deviceMajorMinor'] != null, 'Required key "StorageDestroyOutcomeView[deviceMajorMinor]" has a null value in JSON.');
        return true;
      }());

      return StorageDestroyOutcomeView(
        spaceUid: mapValueOfType<String>(json, r'spaceUid')!,
        name: mapValueOfType<String>(json, r'name')!,
        management: mapValueOfType<String>(json, r'management')!,
        deviceRef: mapValueOfType<String>(json, r'deviceRef')!,
        cleared: mapValueOfType<bool>(json, r'cleared')!,
        clearedFsUuid: mapValueOfType<String>(json, r'clearedFsUuid')!,
        deviceMajorMinor: mapValueOfType<String>(json, r'deviceMajorMinor')!,
      );
    }
    return null;
  }

  static List<StorageDestroyOutcomeView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <StorageDestroyOutcomeView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = StorageDestroyOutcomeView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, StorageDestroyOutcomeView> mapFromJson(dynamic json) {
    final map = <String, StorageDestroyOutcomeView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = StorageDestroyOutcomeView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of StorageDestroyOutcomeView-objects as value to a dart map
  static Map<String, List<StorageDestroyOutcomeView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<StorageDestroyOutcomeView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = StorageDestroyOutcomeView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'spaceUid',
    'name',
    'management',
    'deviceRef',
    'cleared',
    'clearedFsUuid',
    'deviceMajorMinor',
  };
}
