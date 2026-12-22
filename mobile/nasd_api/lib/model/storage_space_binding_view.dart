//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class StorageSpaceBindingView {
  /// Returns a new [StorageSpaceBindingView] instance.
  StorageSpaceBindingView({
    required this.uid,
    required this.spaceUid,
    required this.provider,
    this.fsUuid,
    this.wwn,
    this.serial,
    this.path,
    required this.createdAt,
  });

  String uid;

  String spaceUid;

  String provider;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? fsUuid;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? wwn;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? serial;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? path;

  String createdAt;

  @override
  bool operator ==(Object other) => identical(this, other) || other is StorageSpaceBindingView &&
    other.uid == uid &&
    other.spaceUid == spaceUid &&
    other.provider == provider &&
    other.fsUuid == fsUuid &&
    other.wwn == wwn &&
    other.serial == serial &&
    other.path == path &&
    other.createdAt == createdAt;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (uid.hashCode) +
    (spaceUid.hashCode) +
    (provider.hashCode) +
    (fsUuid == null ? 0 : fsUuid!.hashCode) +
    (wwn == null ? 0 : wwn!.hashCode) +
    (serial == null ? 0 : serial!.hashCode) +
    (path == null ? 0 : path!.hashCode) +
    (createdAt.hashCode);

  @override
  String toString() => 'StorageSpaceBindingView[uid=$uid, spaceUid=$spaceUid, provider=$provider, fsUuid=$fsUuid, wwn=$wwn, serial=$serial, path=$path, createdAt=$createdAt]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'uid'] = this.uid;
      json[r'spaceUid'] = this.spaceUid;
      json[r'provider'] = this.provider;
    if (this.fsUuid != null) {
      json[r'fsUuid'] = this.fsUuid;
    } else {
      json[r'fsUuid'] = null;
    }
    if (this.wwn != null) {
      json[r'wwn'] = this.wwn;
    } else {
      json[r'wwn'] = null;
    }
    if (this.serial != null) {
      json[r'serial'] = this.serial;
    } else {
      json[r'serial'] = null;
    }
    if (this.path != null) {
      json[r'path'] = this.path;
    } else {
      json[r'path'] = null;
    }
      json[r'createdAt'] = this.createdAt;
    return json;
  }

  /// Returns a new [StorageSpaceBindingView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static StorageSpaceBindingView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'uid'), 'Required key "StorageSpaceBindingView[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "StorageSpaceBindingView[uid]" has a null value in JSON.');
        assert(json.containsKey(r'spaceUid'), 'Required key "StorageSpaceBindingView[spaceUid]" is missing from JSON.');
        assert(json[r'spaceUid'] != null, 'Required key "StorageSpaceBindingView[spaceUid]" has a null value in JSON.');
        assert(json.containsKey(r'provider'), 'Required key "StorageSpaceBindingView[provider]" is missing from JSON.');
        assert(json[r'provider'] != null, 'Required key "StorageSpaceBindingView[provider]" has a null value in JSON.');
        assert(json.containsKey(r'createdAt'), 'Required key "StorageSpaceBindingView[createdAt]" is missing from JSON.');
        assert(json[r'createdAt'] != null, 'Required key "StorageSpaceBindingView[createdAt]" has a null value in JSON.');
        return true;
      }());

      return StorageSpaceBindingView(
        uid: mapValueOfType<String>(json, r'uid')!,
        spaceUid: mapValueOfType<String>(json, r'spaceUid')!,
        provider: mapValueOfType<String>(json, r'provider')!,
        fsUuid: mapValueOfType<String>(json, r'fsUuid'),
        wwn: mapValueOfType<String>(json, r'wwn'),
        serial: mapValueOfType<String>(json, r'serial'),
        path: mapValueOfType<String>(json, r'path'),
        createdAt: mapValueOfType<String>(json, r'createdAt')!,
      );
    }
    return null;
  }

  static List<StorageSpaceBindingView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <StorageSpaceBindingView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = StorageSpaceBindingView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, StorageSpaceBindingView> mapFromJson(dynamic json) {
    final map = <String, StorageSpaceBindingView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = StorageSpaceBindingView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of StorageSpaceBindingView-objects as value to a dart map
  static Map<String, List<StorageSpaceBindingView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<StorageSpaceBindingView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = StorageSpaceBindingView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'uid',
    'spaceUid',
    'provider',
    'createdAt',
  };
}
