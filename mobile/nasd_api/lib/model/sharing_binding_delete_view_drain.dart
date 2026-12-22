//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SharingBindingDeleteViewDrain {
  /// Returns a new [SharingBindingDeleteViewDrain] instance.
  SharingBindingDeleteViewDrain({
    required this.state,
    required this.share,
    this.detail,
  });

  /// 协议腿三态结局:drained/still-connected/unknown(unknown 不是成功,也不盲重试)
  String state;

  String share;

  /// 携带范围与成因(state=unknown 时必读)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? detail;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SharingBindingDeleteViewDrain &&
    other.state == state &&
    other.share == share &&
    other.detail == detail;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (state.hashCode) +
    (share.hashCode) +
    (detail == null ? 0 : detail!.hashCode);

  @override
  String toString() => 'SharingBindingDeleteViewDrain[state=$state, share=$share, detail=$detail]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'state'] = this.state;
      json[r'share'] = this.share;
    if (this.detail != null) {
      json[r'detail'] = this.detail;
    } else {
      json[r'detail'] = null;
    }
    return json;
  }

  /// Returns a new [SharingBindingDeleteViewDrain] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SharingBindingDeleteViewDrain? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'state'), 'Required key "SharingBindingDeleteViewDrain[state]" is missing from JSON.');
        assert(json[r'state'] != null, 'Required key "SharingBindingDeleteViewDrain[state]" has a null value in JSON.');
        assert(json.containsKey(r'share'), 'Required key "SharingBindingDeleteViewDrain[share]" is missing from JSON.');
        assert(json[r'share'] != null, 'Required key "SharingBindingDeleteViewDrain[share]" has a null value in JSON.');
        return true;
      }());

      return SharingBindingDeleteViewDrain(
        state: mapValueOfType<String>(json, r'state')!,
        share: mapValueOfType<String>(json, r'share')!,
        detail: mapValueOfType<String>(json, r'detail'),
      );
    }
    return null;
  }

  static List<SharingBindingDeleteViewDrain> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingBindingDeleteViewDrain>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingBindingDeleteViewDrain.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SharingBindingDeleteViewDrain> mapFromJson(dynamic json) {
    final map = <String, SharingBindingDeleteViewDrain>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SharingBindingDeleteViewDrain.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SharingBindingDeleteViewDrain-objects as value to a dart map
  static Map<String, List<SharingBindingDeleteViewDrain>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SharingBindingDeleteViewDrain>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SharingBindingDeleteViewDrain.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'state',
    'share',
  };
}
