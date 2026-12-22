//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SnapshotCapabilityView {
  /// Returns a new [SnapshotCapabilityView] instance.
  SnapshotCapabilityView({
    required this.spaceUid,
    required this.supported,
    this.reason,
  });

  String spaceUid;

  bool supported;

  /// 禁用词 SNAPSHOT_ENGINE_NOT_WIRED/BACKEND_NO_SNAPSHOT_SUPPORT 逐字
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? reason;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SnapshotCapabilityView &&
    other.spaceUid == spaceUid &&
    other.supported == supported &&
    other.reason == reason;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (spaceUid.hashCode) +
    (supported.hashCode) +
    (reason == null ? 0 : reason!.hashCode);

  @override
  String toString() => 'SnapshotCapabilityView[spaceUid=$spaceUid, supported=$supported, reason=$reason]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'spaceUid'] = this.spaceUid;
      json[r'supported'] = this.supported;
    if (this.reason != null) {
      json[r'reason'] = this.reason;
    } else {
      json[r'reason'] = null;
    }
    return json;
  }

  /// Returns a new [SnapshotCapabilityView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SnapshotCapabilityView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'spaceUid'), 'Required key "SnapshotCapabilityView[spaceUid]" is missing from JSON.');
        assert(json[r'spaceUid'] != null, 'Required key "SnapshotCapabilityView[spaceUid]" has a null value in JSON.');
        assert(json.containsKey(r'supported'), 'Required key "SnapshotCapabilityView[supported]" is missing from JSON.');
        assert(json[r'supported'] != null, 'Required key "SnapshotCapabilityView[supported]" has a null value in JSON.');
        return true;
      }());

      return SnapshotCapabilityView(
        spaceUid: mapValueOfType<String>(json, r'spaceUid')!,
        supported: mapValueOfType<bool>(json, r'supported')!,
        reason: mapValueOfType<String>(json, r'reason'),
      );
    }
    return null;
  }

  static List<SnapshotCapabilityView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SnapshotCapabilityView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SnapshotCapabilityView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SnapshotCapabilityView> mapFromJson(dynamic json) {
    final map = <String, SnapshotCapabilityView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SnapshotCapabilityView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SnapshotCapabilityView-objects as value to a dart map
  static Map<String, List<SnapshotCapabilityView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SnapshotCapabilityView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SnapshotCapabilityView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'spaceUid',
    'supported',
  };
}
