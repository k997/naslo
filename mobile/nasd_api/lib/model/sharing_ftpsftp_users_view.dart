//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SharingFTPSFTPUsersView {
  /// Returns a new [SharingFTPSFTPUsersView] instance.
  SharingFTPSFTPUsersView({
    required this.instanceUid,
    this.users = const [],
    this.pending = const [],
  });

  String instanceUid;

  List<SharingFTPSFTPUserView> users;

  /// 已授权(RW/RO)但凭据未供给的账号——不在 dump 里,门是关闭的(smb valid users 关门先例的 ftpsftp 同形)
  List<String> pending;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SharingFTPSFTPUsersView &&
    other.instanceUid == instanceUid &&
    _deepEquality.equals(other.users, users) &&
    _deepEquality.equals(other.pending, pending);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (instanceUid.hashCode) +
    (users.hashCode) +
    (pending.hashCode);

  @override
  String toString() => 'SharingFTPSFTPUsersView[instanceUid=$instanceUid, users=$users, pending=$pending]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'instanceUid'] = this.instanceUid;
      json[r'users'] = this.users;
      json[r'pending'] = this.pending;
    return json;
  }

  /// Returns a new [SharingFTPSFTPUsersView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SharingFTPSFTPUsersView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'instanceUid'), 'Required key "SharingFTPSFTPUsersView[instanceUid]" is missing from JSON.');
        assert(json[r'instanceUid'] != null, 'Required key "SharingFTPSFTPUsersView[instanceUid]" has a null value in JSON.');
        assert(json.containsKey(r'users'), 'Required key "SharingFTPSFTPUsersView[users]" is missing from JSON.');
        assert(json[r'users'] != null, 'Required key "SharingFTPSFTPUsersView[users]" has a null value in JSON.');
        assert(json.containsKey(r'pending'), 'Required key "SharingFTPSFTPUsersView[pending]" is missing from JSON.');
        assert(json[r'pending'] != null, 'Required key "SharingFTPSFTPUsersView[pending]" has a null value in JSON.');
        return true;
      }());

      return SharingFTPSFTPUsersView(
        instanceUid: mapValueOfType<String>(json, r'instanceUid')!,
        users: SharingFTPSFTPUserView.listFromJson(json[r'users']),
        pending: json[r'pending'] is Iterable
            ? (json[r'pending'] as Iterable).cast<String>().toList(growable: false)
            : const [],
      );
    }
    return null;
  }

  static List<SharingFTPSFTPUsersView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingFTPSFTPUsersView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingFTPSFTPUsersView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SharingFTPSFTPUsersView> mapFromJson(dynamic json) {
    final map = <String, SharingFTPSFTPUsersView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SharingFTPSFTPUsersView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SharingFTPSFTPUsersView-objects as value to a dart map
  static Map<String, List<SharingFTPSFTPUsersView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SharingFTPSFTPUsersView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SharingFTPSFTPUsersView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'instanceUid',
    'users',
    'pending',
  };
}
