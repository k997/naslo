//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class StorageSpaceView {
  /// Returns a new [StorageSpaceView] instance.
  StorageSpaceView({
    required this.uid,
    required this.name,
    required this.management,
    required this.availability,
    required this.confirmedRevision,
    required this.observedRevision,
    required this.entityVersion,
    required this.drift,
    required this.createdAt,
    required this.updatedAt,
  });

  String uid;

  String name;

  String management;

  String availability;

  int confirmedRevision;

  int observedRevision;

  int entityVersion;

  /// Clean/Changed 轴的 Changed 呈现(§3.2,不落库)
  bool drift;

  String createdAt;

  String updatedAt;

  @override
  bool operator ==(Object other) => identical(this, other) || other is StorageSpaceView &&
    other.uid == uid &&
    other.name == name &&
    other.management == management &&
    other.availability == availability &&
    other.confirmedRevision == confirmedRevision &&
    other.observedRevision == observedRevision &&
    other.entityVersion == entityVersion &&
    other.drift == drift &&
    other.createdAt == createdAt &&
    other.updatedAt == updatedAt;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (uid.hashCode) +
    (name.hashCode) +
    (management.hashCode) +
    (availability.hashCode) +
    (confirmedRevision.hashCode) +
    (observedRevision.hashCode) +
    (entityVersion.hashCode) +
    (drift.hashCode) +
    (createdAt.hashCode) +
    (updatedAt.hashCode);

  @override
  String toString() => 'StorageSpaceView[uid=$uid, name=$name, management=$management, availability=$availability, confirmedRevision=$confirmedRevision, observedRevision=$observedRevision, entityVersion=$entityVersion, drift=$drift, createdAt=$createdAt, updatedAt=$updatedAt]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'uid'] = this.uid;
      json[r'name'] = this.name;
      json[r'management'] = this.management;
      json[r'availability'] = this.availability;
      json[r'confirmedRevision'] = this.confirmedRevision;
      json[r'observedRevision'] = this.observedRevision;
      json[r'entityVersion'] = this.entityVersion;
      json[r'drift'] = this.drift;
      json[r'createdAt'] = this.createdAt;
      json[r'updatedAt'] = this.updatedAt;
    return json;
  }

  /// Returns a new [StorageSpaceView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static StorageSpaceView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'uid'), 'Required key "StorageSpaceView[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "StorageSpaceView[uid]" has a null value in JSON.');
        assert(json.containsKey(r'name'), 'Required key "StorageSpaceView[name]" is missing from JSON.');
        assert(json[r'name'] != null, 'Required key "StorageSpaceView[name]" has a null value in JSON.');
        assert(json.containsKey(r'management'), 'Required key "StorageSpaceView[management]" is missing from JSON.');
        assert(json[r'management'] != null, 'Required key "StorageSpaceView[management]" has a null value in JSON.');
        assert(json.containsKey(r'availability'), 'Required key "StorageSpaceView[availability]" is missing from JSON.');
        assert(json[r'availability'] != null, 'Required key "StorageSpaceView[availability]" has a null value in JSON.');
        assert(json.containsKey(r'confirmedRevision'), 'Required key "StorageSpaceView[confirmedRevision]" is missing from JSON.');
        assert(json[r'confirmedRevision'] != null, 'Required key "StorageSpaceView[confirmedRevision]" has a null value in JSON.');
        assert(json.containsKey(r'observedRevision'), 'Required key "StorageSpaceView[observedRevision]" is missing from JSON.');
        assert(json[r'observedRevision'] != null, 'Required key "StorageSpaceView[observedRevision]" has a null value in JSON.');
        assert(json.containsKey(r'entityVersion'), 'Required key "StorageSpaceView[entityVersion]" is missing from JSON.');
        assert(json[r'entityVersion'] != null, 'Required key "StorageSpaceView[entityVersion]" has a null value in JSON.');
        assert(json.containsKey(r'drift'), 'Required key "StorageSpaceView[drift]" is missing from JSON.');
        assert(json[r'drift'] != null, 'Required key "StorageSpaceView[drift]" has a null value in JSON.');
        assert(json.containsKey(r'createdAt'), 'Required key "StorageSpaceView[createdAt]" is missing from JSON.');
        assert(json[r'createdAt'] != null, 'Required key "StorageSpaceView[createdAt]" has a null value in JSON.');
        assert(json.containsKey(r'updatedAt'), 'Required key "StorageSpaceView[updatedAt]" is missing from JSON.');
        assert(json[r'updatedAt'] != null, 'Required key "StorageSpaceView[updatedAt]" has a null value in JSON.');
        return true;
      }());

      return StorageSpaceView(
        uid: mapValueOfType<String>(json, r'uid')!,
        name: mapValueOfType<String>(json, r'name')!,
        management: mapValueOfType<String>(json, r'management')!,
        availability: mapValueOfType<String>(json, r'availability')!,
        confirmedRevision: mapValueOfType<int>(json, r'confirmedRevision')!,
        observedRevision: mapValueOfType<int>(json, r'observedRevision')!,
        entityVersion: mapValueOfType<int>(json, r'entityVersion')!,
        drift: mapValueOfType<bool>(json, r'drift')!,
        createdAt: mapValueOfType<String>(json, r'createdAt')!,
        updatedAt: mapValueOfType<String>(json, r'updatedAt')!,
      );
    }
    return null;
  }

  static List<StorageSpaceView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <StorageSpaceView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = StorageSpaceView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, StorageSpaceView> mapFromJson(dynamic json) {
    final map = <String, StorageSpaceView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = StorageSpaceView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of StorageSpaceView-objects as value to a dart map
  static Map<String, List<StorageSpaceView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<StorageSpaceView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = StorageSpaceView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'uid',
    'name',
    'management',
    'availability',
    'confirmedRevision',
    'observedRevision',
    'entityVersion',
    'drift',
    'createdAt',
    'updatedAt',
  };
}
