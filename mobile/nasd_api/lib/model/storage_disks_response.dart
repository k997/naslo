//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class StorageDisksResponse {
  /// Returns a new [StorageDisksResponse] instance.
  StorageDisksResponse({
    required this.scan,
    this.disks = const [],
  });

  StorageScanView? scan;

  List<StorageDiskView> disks;

  @override
  bool operator ==(Object other) => identical(this, other) || other is StorageDisksResponse &&
    other.scan == scan &&
    _deepEquality.equals(other.disks, disks);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (scan == null ? 0 : scan!.hashCode) +
    (disks.hashCode);

  @override
  String toString() => 'StorageDisksResponse[scan=$scan, disks=$disks]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
    if (this.scan != null) {
      json[r'scan'] = this.scan;
    } else {
      json[r'scan'] = null;
    }
      json[r'disks'] = this.disks;
    return json;
  }

  /// Returns a new [StorageDisksResponse] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static StorageDisksResponse? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'scan'), 'Required key "StorageDisksResponse[scan]" is missing from JSON.');
        assert(json.containsKey(r'disks'), 'Required key "StorageDisksResponse[disks]" is missing from JSON.');
        assert(json[r'disks'] != null, 'Required key "StorageDisksResponse[disks]" has a null value in JSON.');
        return true;
      }());

      return StorageDisksResponse(
        scan: StorageScanView.fromJson(json[r'scan']),
        disks: StorageDiskView.listFromJson(json[r'disks']),
      );
    }
    return null;
  }

  static List<StorageDisksResponse> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <StorageDisksResponse>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = StorageDisksResponse.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, StorageDisksResponse> mapFromJson(dynamic json) {
    final map = <String, StorageDisksResponse>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = StorageDisksResponse.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of StorageDisksResponse-objects as value to a dart map
  static Map<String, List<StorageDisksResponse>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<StorageDisksResponse>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = StorageDisksResponse.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'scan',
    'disks',
  };
}
