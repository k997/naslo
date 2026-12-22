//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class StorageSpaceDetailView {
  /// Returns a new [StorageSpaceDetailView] instance.
  StorageSpaceDetailView({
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
    required this.binding,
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

  StorageSpaceBindingView? binding;

  @override
  bool operator ==(Object other) => identical(this, other) || other is StorageSpaceDetailView &&
    other.uid == uid &&
    other.name == name &&
    other.management == management &&
    other.availability == availability &&
    other.confirmedRevision == confirmedRevision &&
    other.observedRevision == observedRevision &&
    other.entityVersion == entityVersion &&
    other.drift == drift &&
    other.createdAt == createdAt &&
    other.updatedAt == updatedAt &&
    other.binding == binding;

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
    (updatedAt.hashCode) +
    (binding == null ? 0 : binding!.hashCode);

  @override
  String toString() => 'StorageSpaceDetailView[uid=$uid, name=$name, management=$management, availability=$availability, confirmedRevision=$confirmedRevision, observedRevision=$observedRevision, entityVersion=$entityVersion, drift=$drift, createdAt=$createdAt, updatedAt=$updatedAt, binding=$binding]';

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
    if (this.binding != null) {
      json[r'binding'] = this.binding;
    } else {
      json[r'binding'] = null;
    }
    return json;
  }

  /// Returns a new [StorageSpaceDetailView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static StorageSpaceDetailView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'uid'), 'Required key "StorageSpaceDetailView[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "StorageSpaceDetailView[uid]" has a null value in JSON.');
        assert(json.containsKey(r'name'), 'Required key "StorageSpaceDetailView[name]" is missing from JSON.');
        assert(json[r'name'] != null, 'Required key "StorageSpaceDetailView[name]" has a null value in JSON.');
        assert(json.containsKey(r'management'), 'Required key "StorageSpaceDetailView[management]" is missing from JSON.');
        assert(json[r'management'] != null, 'Required key "StorageSpaceDetailView[management]" has a null value in JSON.');
        assert(json.containsKey(r'availability'), 'Required key "StorageSpaceDetailView[availability]" is missing from JSON.');
        assert(json[r'availability'] != null, 'Required key "StorageSpaceDetailView[availability]" has a null value in JSON.');
        assert(json.containsKey(r'confirmedRevision'), 'Required key "StorageSpaceDetailView[confirmedRevision]" is missing from JSON.');
        assert(json[r'confirmedRevision'] != null, 'Required key "StorageSpaceDetailView[confirmedRevision]" has a null value in JSON.');
        assert(json.containsKey(r'observedRevision'), 'Required key "StorageSpaceDetailView[observedRevision]" is missing from JSON.');
        assert(json[r'observedRevision'] != null, 'Required key "StorageSpaceDetailView[observedRevision]" has a null value in JSON.');
        assert(json.containsKey(r'entityVersion'), 'Required key "StorageSpaceDetailView[entityVersion]" is missing from JSON.');
        assert(json[r'entityVersion'] != null, 'Required key "StorageSpaceDetailView[entityVersion]" has a null value in JSON.');
        assert(json.containsKey(r'drift'), 'Required key "StorageSpaceDetailView[drift]" is missing from JSON.');
        assert(json[r'drift'] != null, 'Required key "StorageSpaceDetailView[drift]" has a null value in JSON.');
        assert(json.containsKey(r'createdAt'), 'Required key "StorageSpaceDetailView[createdAt]" is missing from JSON.');
        assert(json[r'createdAt'] != null, 'Required key "StorageSpaceDetailView[createdAt]" has a null value in JSON.');
        assert(json.containsKey(r'updatedAt'), 'Required key "StorageSpaceDetailView[updatedAt]" is missing from JSON.');
        assert(json[r'updatedAt'] != null, 'Required key "StorageSpaceDetailView[updatedAt]" has a null value in JSON.');
        assert(json.containsKey(r'binding'), 'Required key "StorageSpaceDetailView[binding]" is missing from JSON.');
        return true;
      }());

      return StorageSpaceDetailView(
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
        binding: StorageSpaceBindingView.fromJson(json[r'binding']),
      );
    }
    return null;
  }

  static List<StorageSpaceDetailView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <StorageSpaceDetailView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = StorageSpaceDetailView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, StorageSpaceDetailView> mapFromJson(dynamic json) {
    final map = <String, StorageSpaceDetailView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = StorageSpaceDetailView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of StorageSpaceDetailView-objects as value to a dart map
  static Map<String, List<StorageSpaceDetailView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<StorageSpaceDetailView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = StorageSpaceDetailView.listFromJson(entry.value, growable: growable,);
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
    'binding',
  };
}
