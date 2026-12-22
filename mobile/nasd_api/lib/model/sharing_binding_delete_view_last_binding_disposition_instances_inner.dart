//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SharingBindingDeleteViewLastBindingDispositionInstancesInner {
  /// Returns a new [SharingBindingDeleteViewLastBindingDispositionInstancesInner] instance.
  SharingBindingDeleteViewLastBindingDispositionInstancesInner({
    required this.instanceUid,
    required this.provider,
    required this.creation,
    required this.disposition,
    this.detail,
  });

  String instanceUid;

  String provider;

  String creation;

  /// 处置词汇:instance-retained / reference-removed(两分支都不自动产生停止或删除授权)
  String disposition;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? detail;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SharingBindingDeleteViewLastBindingDispositionInstancesInner &&
    other.instanceUid == instanceUid &&
    other.provider == provider &&
    other.creation == creation &&
    other.disposition == disposition &&
    other.detail == detail;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (instanceUid.hashCode) +
    (provider.hashCode) +
    (creation.hashCode) +
    (disposition.hashCode) +
    (detail == null ? 0 : detail!.hashCode);

  @override
  String toString() => 'SharingBindingDeleteViewLastBindingDispositionInstancesInner[instanceUid=$instanceUid, provider=$provider, creation=$creation, disposition=$disposition, detail=$detail]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'instanceUid'] = this.instanceUid;
      json[r'provider'] = this.provider;
      json[r'creation'] = this.creation;
      json[r'disposition'] = this.disposition;
    if (this.detail != null) {
      json[r'detail'] = this.detail;
    } else {
      json[r'detail'] = null;
    }
    return json;
  }

  /// Returns a new [SharingBindingDeleteViewLastBindingDispositionInstancesInner] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SharingBindingDeleteViewLastBindingDispositionInstancesInner? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'instanceUid'), 'Required key "SharingBindingDeleteViewLastBindingDispositionInstancesInner[instanceUid]" is missing from JSON.');
        assert(json[r'instanceUid'] != null, 'Required key "SharingBindingDeleteViewLastBindingDispositionInstancesInner[instanceUid]" has a null value in JSON.');
        assert(json.containsKey(r'provider'), 'Required key "SharingBindingDeleteViewLastBindingDispositionInstancesInner[provider]" is missing from JSON.');
        assert(json[r'provider'] != null, 'Required key "SharingBindingDeleteViewLastBindingDispositionInstancesInner[provider]" has a null value in JSON.');
        assert(json.containsKey(r'creation'), 'Required key "SharingBindingDeleteViewLastBindingDispositionInstancesInner[creation]" is missing from JSON.');
        assert(json[r'creation'] != null, 'Required key "SharingBindingDeleteViewLastBindingDispositionInstancesInner[creation]" has a null value in JSON.');
        assert(json.containsKey(r'disposition'), 'Required key "SharingBindingDeleteViewLastBindingDispositionInstancesInner[disposition]" is missing from JSON.');
        assert(json[r'disposition'] != null, 'Required key "SharingBindingDeleteViewLastBindingDispositionInstancesInner[disposition]" has a null value in JSON.');
        return true;
      }());

      return SharingBindingDeleteViewLastBindingDispositionInstancesInner(
        instanceUid: mapValueOfType<String>(json, r'instanceUid')!,
        provider: mapValueOfType<String>(json, r'provider')!,
        creation: mapValueOfType<String>(json, r'creation')!,
        disposition: mapValueOfType<String>(json, r'disposition')!,
        detail: mapValueOfType<String>(json, r'detail'),
      );
    }
    return null;
  }

  static List<SharingBindingDeleteViewLastBindingDispositionInstancesInner> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingBindingDeleteViewLastBindingDispositionInstancesInner>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingBindingDeleteViewLastBindingDispositionInstancesInner.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SharingBindingDeleteViewLastBindingDispositionInstancesInner> mapFromJson(dynamic json) {
    final map = <String, SharingBindingDeleteViewLastBindingDispositionInstancesInner>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SharingBindingDeleteViewLastBindingDispositionInstancesInner.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SharingBindingDeleteViewLastBindingDispositionInstancesInner-objects as value to a dart map
  static Map<String, List<SharingBindingDeleteViewLastBindingDispositionInstancesInner>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SharingBindingDeleteViewLastBindingDispositionInstancesInner>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SharingBindingDeleteViewLastBindingDispositionInstancesInner.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'instanceUid',
    'provider',
    'creation',
    'disposition',
  };
}
