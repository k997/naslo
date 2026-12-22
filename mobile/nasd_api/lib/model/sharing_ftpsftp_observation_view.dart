//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SharingFTPSFTPObservationView {
  /// Returns a new [SharingFTPSFTPObservationView] instance.
  SharingFTPSFTPObservationView({
    required this.instanceUid,
    required this.availability,
    this.bindings = const [],
    required this.config,
    required this.users,
    required this.renderedConfig,
    required this.renderedUsers,
  });

  String instanceUid;

  /// storage availability 词汇(Available/Unavailable/Unknown)
  String availability;

  List<SharingFTPSFTPObservationViewBindingsInner> bindings;

  SharingFTPSFTPObservationViewConfig config;

  SharingFTPSFTPObservationViewUsers users;

  SharingFTPSFTPObservationViewRenderedConfig renderedConfig;

  SharingFTPSFTPObservationViewRenderedUsers renderedUsers;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SharingFTPSFTPObservationView &&
    other.instanceUid == instanceUid &&
    other.availability == availability &&
    _deepEquality.equals(other.bindings, bindings) &&
    other.config == config &&
    other.users == users &&
    other.renderedConfig == renderedConfig &&
    other.renderedUsers == renderedUsers;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (instanceUid.hashCode) +
    (availability.hashCode) +
    (bindings.hashCode) +
    (config.hashCode) +
    (users.hashCode) +
    (renderedConfig.hashCode) +
    (renderedUsers.hashCode);

  @override
  String toString() => 'SharingFTPSFTPObservationView[instanceUid=$instanceUid, availability=$availability, bindings=$bindings, config=$config, users=$users, renderedConfig=$renderedConfig, renderedUsers=$renderedUsers]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'instanceUid'] = this.instanceUid;
      json[r'availability'] = this.availability;
      json[r'bindings'] = this.bindings;
      json[r'config'] = this.config;
      json[r'users'] = this.users;
      json[r'renderedConfig'] = this.renderedConfig;
      json[r'renderedUsers'] = this.renderedUsers;
    return json;
  }

  /// Returns a new [SharingFTPSFTPObservationView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SharingFTPSFTPObservationView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'instanceUid'), 'Required key "SharingFTPSFTPObservationView[instanceUid]" is missing from JSON.');
        assert(json[r'instanceUid'] != null, 'Required key "SharingFTPSFTPObservationView[instanceUid]" has a null value in JSON.');
        assert(json.containsKey(r'availability'), 'Required key "SharingFTPSFTPObservationView[availability]" is missing from JSON.');
        assert(json[r'availability'] != null, 'Required key "SharingFTPSFTPObservationView[availability]" has a null value in JSON.');
        assert(json.containsKey(r'bindings'), 'Required key "SharingFTPSFTPObservationView[bindings]" is missing from JSON.');
        assert(json[r'bindings'] != null, 'Required key "SharingFTPSFTPObservationView[bindings]" has a null value in JSON.');
        assert(json.containsKey(r'config'), 'Required key "SharingFTPSFTPObservationView[config]" is missing from JSON.');
        assert(json[r'config'] != null, 'Required key "SharingFTPSFTPObservationView[config]" has a null value in JSON.');
        assert(json.containsKey(r'users'), 'Required key "SharingFTPSFTPObservationView[users]" is missing from JSON.');
        assert(json[r'users'] != null, 'Required key "SharingFTPSFTPObservationView[users]" has a null value in JSON.');
        assert(json.containsKey(r'renderedConfig'), 'Required key "SharingFTPSFTPObservationView[renderedConfig]" is missing from JSON.');
        assert(json[r'renderedConfig'] != null, 'Required key "SharingFTPSFTPObservationView[renderedConfig]" has a null value in JSON.');
        assert(json.containsKey(r'renderedUsers'), 'Required key "SharingFTPSFTPObservationView[renderedUsers]" is missing from JSON.');
        assert(json[r'renderedUsers'] != null, 'Required key "SharingFTPSFTPObservationView[renderedUsers]" has a null value in JSON.');
        return true;
      }());

      return SharingFTPSFTPObservationView(
        instanceUid: mapValueOfType<String>(json, r'instanceUid')!,
        availability: mapValueOfType<String>(json, r'availability')!,
        bindings: SharingFTPSFTPObservationViewBindingsInner.listFromJson(json[r'bindings']),
        config: SharingFTPSFTPObservationViewConfig.fromJson(json[r'config'])!,
        users: SharingFTPSFTPObservationViewUsers.fromJson(json[r'users'])!,
        renderedConfig: SharingFTPSFTPObservationViewRenderedConfig.fromJson(json[r'renderedConfig'])!,
        renderedUsers: SharingFTPSFTPObservationViewRenderedUsers.fromJson(json[r'renderedUsers'])!,
      );
    }
    return null;
  }

  static List<SharingFTPSFTPObservationView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingFTPSFTPObservationView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingFTPSFTPObservationView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SharingFTPSFTPObservationView> mapFromJson(dynamic json) {
    final map = <String, SharingFTPSFTPObservationView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SharingFTPSFTPObservationView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SharingFTPSFTPObservationView-objects as value to a dart map
  static Map<String, List<SharingFTPSFTPObservationView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SharingFTPSFTPObservationView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SharingFTPSFTPObservationView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'instanceUid',
    'availability',
    'bindings',
    'config',
    'users',
    'renderedConfig',
    'renderedUsers',
  };
}
