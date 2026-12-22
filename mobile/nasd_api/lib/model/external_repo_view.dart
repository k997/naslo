//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class ExternalRepoView {
  /// Returns a new [ExternalRepoView] instance.
  ExternalRepoView({
    required this.uid,
    required this.engine,
    required this.location,
    required this.observed,
    required this.registeredAt,
    required this.lastVerifiedAt,
  });

  String uid;

  String engine;

  String location;

  ExternalRepoIdentityView observed;

  String registeredAt;

  String lastVerifiedAt;

  @override
  bool operator ==(Object other) => identical(this, other) || other is ExternalRepoView &&
    other.uid == uid &&
    other.engine == engine &&
    other.location == location &&
    other.observed == observed &&
    other.registeredAt == registeredAt &&
    other.lastVerifiedAt == lastVerifiedAt;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (uid.hashCode) +
    (engine.hashCode) +
    (location.hashCode) +
    (observed.hashCode) +
    (registeredAt.hashCode) +
    (lastVerifiedAt.hashCode);

  @override
  String toString() => 'ExternalRepoView[uid=$uid, engine=$engine, location=$location, observed=$observed, registeredAt=$registeredAt, lastVerifiedAt=$lastVerifiedAt]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'uid'] = this.uid;
      json[r'engine'] = this.engine;
      json[r'location'] = this.location;
      json[r'observed'] = this.observed;
      json[r'registeredAt'] = this.registeredAt;
      json[r'lastVerifiedAt'] = this.lastVerifiedAt;
    return json;
  }

  /// Returns a new [ExternalRepoView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static ExternalRepoView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'uid'), 'Required key "ExternalRepoView[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "ExternalRepoView[uid]" has a null value in JSON.');
        assert(json.containsKey(r'engine'), 'Required key "ExternalRepoView[engine]" is missing from JSON.');
        assert(json[r'engine'] != null, 'Required key "ExternalRepoView[engine]" has a null value in JSON.');
        assert(json.containsKey(r'location'), 'Required key "ExternalRepoView[location]" is missing from JSON.');
        assert(json[r'location'] != null, 'Required key "ExternalRepoView[location]" has a null value in JSON.');
        assert(json.containsKey(r'observed'), 'Required key "ExternalRepoView[observed]" is missing from JSON.');
        assert(json[r'observed'] != null, 'Required key "ExternalRepoView[observed]" has a null value in JSON.');
        assert(json.containsKey(r'registeredAt'), 'Required key "ExternalRepoView[registeredAt]" is missing from JSON.');
        assert(json[r'registeredAt'] != null, 'Required key "ExternalRepoView[registeredAt]" has a null value in JSON.');
        assert(json.containsKey(r'lastVerifiedAt'), 'Required key "ExternalRepoView[lastVerifiedAt]" is missing from JSON.');
        assert(json[r'lastVerifiedAt'] != null, 'Required key "ExternalRepoView[lastVerifiedAt]" has a null value in JSON.');
        return true;
      }());

      return ExternalRepoView(
        uid: mapValueOfType<String>(json, r'uid')!,
        engine: mapValueOfType<String>(json, r'engine')!,
        location: mapValueOfType<String>(json, r'location')!,
        observed: ExternalRepoIdentityView.fromJson(json[r'observed'])!,
        registeredAt: mapValueOfType<String>(json, r'registeredAt')!,
        lastVerifiedAt: mapValueOfType<String>(json, r'lastVerifiedAt')!,
      );
    }
    return null;
  }

  static List<ExternalRepoView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <ExternalRepoView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = ExternalRepoView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, ExternalRepoView> mapFromJson(dynamic json) {
    final map = <String, ExternalRepoView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = ExternalRepoView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of ExternalRepoView-objects as value to a dart map
  static Map<String, List<ExternalRepoView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<ExternalRepoView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = ExternalRepoView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'uid',
    'engine',
    'location',
    'observed',
    'registeredAt',
    'lastVerifiedAt',
  };
}
