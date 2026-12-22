//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class StorageDiskInitOutcomeView {
  /// Returns a new [StorageDiskInitOutcomeView] instance.
  StorageDiskInitOutcomeView({
    required this.deviceMajorMinor,
    required this.table,
    required this.partition,
    required this.fsType,
    required this.fsUuid,
    this.stableDeviceRef,
    this.space,
  });

  String deviceMajorMinor;

  String table;

  StoragePartitionReceiptView partition;

  String fsType;

  String fsUuid;

  /// 跨重启稳定引用(仅 GPT 携带)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? stableDeviceRef;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  StorageInitSpaceView? space;

  @override
  bool operator ==(Object other) => identical(this, other) || other is StorageDiskInitOutcomeView &&
    other.deviceMajorMinor == deviceMajorMinor &&
    other.table == table &&
    other.partition == partition &&
    other.fsType == fsType &&
    other.fsUuid == fsUuid &&
    other.stableDeviceRef == stableDeviceRef &&
    other.space == space;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (deviceMajorMinor.hashCode) +
    (table.hashCode) +
    (partition.hashCode) +
    (fsType.hashCode) +
    (fsUuid.hashCode) +
    (stableDeviceRef == null ? 0 : stableDeviceRef!.hashCode) +
    (space == null ? 0 : space!.hashCode);

  @override
  String toString() => 'StorageDiskInitOutcomeView[deviceMajorMinor=$deviceMajorMinor, table=$table, partition=$partition, fsType=$fsType, fsUuid=$fsUuid, stableDeviceRef=$stableDeviceRef, space=$space]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'deviceMajorMinor'] = this.deviceMajorMinor;
      json[r'table'] = this.table;
      json[r'partition'] = this.partition;
      json[r'fsType'] = this.fsType;
      json[r'fsUuid'] = this.fsUuid;
    if (this.stableDeviceRef != null) {
      json[r'stableDeviceRef'] = this.stableDeviceRef;
    } else {
      json[r'stableDeviceRef'] = null;
    }
    if (this.space != null) {
      json[r'space'] = this.space;
    } else {
      json[r'space'] = null;
    }
    return json;
  }

  /// Returns a new [StorageDiskInitOutcomeView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static StorageDiskInitOutcomeView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'deviceMajorMinor'), 'Required key "StorageDiskInitOutcomeView[deviceMajorMinor]" is missing from JSON.');
        assert(json[r'deviceMajorMinor'] != null, 'Required key "StorageDiskInitOutcomeView[deviceMajorMinor]" has a null value in JSON.');
        assert(json.containsKey(r'table'), 'Required key "StorageDiskInitOutcomeView[table]" is missing from JSON.');
        assert(json[r'table'] != null, 'Required key "StorageDiskInitOutcomeView[table]" has a null value in JSON.');
        assert(json.containsKey(r'partition'), 'Required key "StorageDiskInitOutcomeView[partition]" is missing from JSON.');
        assert(json[r'partition'] != null, 'Required key "StorageDiskInitOutcomeView[partition]" has a null value in JSON.');
        assert(json.containsKey(r'fsType'), 'Required key "StorageDiskInitOutcomeView[fsType]" is missing from JSON.');
        assert(json[r'fsType'] != null, 'Required key "StorageDiskInitOutcomeView[fsType]" has a null value in JSON.');
        assert(json.containsKey(r'fsUuid'), 'Required key "StorageDiskInitOutcomeView[fsUuid]" is missing from JSON.');
        assert(json[r'fsUuid'] != null, 'Required key "StorageDiskInitOutcomeView[fsUuid]" has a null value in JSON.');
        return true;
      }());

      return StorageDiskInitOutcomeView(
        deviceMajorMinor: mapValueOfType<String>(json, r'deviceMajorMinor')!,
        table: mapValueOfType<String>(json, r'table')!,
        partition: StoragePartitionReceiptView.fromJson(json[r'partition'])!,
        fsType: mapValueOfType<String>(json, r'fsType')!,
        fsUuid: mapValueOfType<String>(json, r'fsUuid')!,
        stableDeviceRef: mapValueOfType<String>(json, r'stableDeviceRef'),
        space: StorageInitSpaceView.fromJson(json[r'space']),
      );
    }
    return null;
  }

  static List<StorageDiskInitOutcomeView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <StorageDiskInitOutcomeView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = StorageDiskInitOutcomeView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, StorageDiskInitOutcomeView> mapFromJson(dynamic json) {
    final map = <String, StorageDiskInitOutcomeView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = StorageDiskInitOutcomeView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of StorageDiskInitOutcomeView-objects as value to a dart map
  static Map<String, List<StorageDiskInitOutcomeView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<StorageDiskInitOutcomeView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = StorageDiskInitOutcomeView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'deviceMajorMinor',
    'table',
    'partition',
    'fsType',
    'fsUuid',
  };
}
