//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SharingFTPSFTPUserEditView {
  /// Returns a new [SharingFTPSFTPUserEditView] instance.
  SharingFTPSFTPUserEditView({
    required this.user,
    required this.apply,
  });

  SharingFTPSFTPUserView user;

  SharingFTPSFTPApplyView apply;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SharingFTPSFTPUserEditView &&
    other.user == user &&
    other.apply == apply;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (user.hashCode) +
    (apply.hashCode);

  @override
  String toString() => 'SharingFTPSFTPUserEditView[user=$user, apply=$apply]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'user'] = this.user;
      json[r'apply'] = this.apply;
    return json;
  }

  /// Returns a new [SharingFTPSFTPUserEditView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SharingFTPSFTPUserEditView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'user'), 'Required key "SharingFTPSFTPUserEditView[user]" is missing from JSON.');
        assert(json[r'user'] != null, 'Required key "SharingFTPSFTPUserEditView[user]" has a null value in JSON.');
        assert(json.containsKey(r'apply'), 'Required key "SharingFTPSFTPUserEditView[apply]" is missing from JSON.');
        assert(json[r'apply'] != null, 'Required key "SharingFTPSFTPUserEditView[apply]" has a null value in JSON.');
        return true;
      }());

      return SharingFTPSFTPUserEditView(
        user: SharingFTPSFTPUserView.fromJson(json[r'user'])!,
        apply: SharingFTPSFTPApplyView.fromJson(json[r'apply'])!,
      );
    }
    return null;
  }

  static List<SharingFTPSFTPUserEditView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingFTPSFTPUserEditView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingFTPSFTPUserEditView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SharingFTPSFTPUserEditView> mapFromJson(dynamic json) {
    final map = <String, SharingFTPSFTPUserEditView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SharingFTPSFTPUserEditView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SharingFTPSFTPUserEditView-objects as value to a dart map
  static Map<String, List<SharingFTPSFTPUserEditView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SharingFTPSFTPUserEditView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SharingFTPSFTPUserEditView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'user',
    'apply',
  };
}
