//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SharingBindingDeleteView {
  /// Returns a new [SharingBindingDeleteView] instance.
  SharingBindingDeleteView({
    required this.bindingUid,
    required this.folderUid,
    required this.drain,
    this.lastBindingDisposition,
  });

  String bindingUid;

  String folderUid;

  SharingBindingDeleteViewDrain drain;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  SharingBindingDeleteViewLastBindingDisposition? lastBindingDisposition;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SharingBindingDeleteView &&
    other.bindingUid == bindingUid &&
    other.folderUid == folderUid &&
    other.drain == drain &&
    other.lastBindingDisposition == lastBindingDisposition;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (bindingUid.hashCode) +
    (folderUid.hashCode) +
    (drain.hashCode) +
    (lastBindingDisposition == null ? 0 : lastBindingDisposition!.hashCode);

  @override
  String toString() => 'SharingBindingDeleteView[bindingUid=$bindingUid, folderUid=$folderUid, drain=$drain, lastBindingDisposition=$lastBindingDisposition]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'bindingUid'] = this.bindingUid;
      json[r'folderUid'] = this.folderUid;
      json[r'drain'] = this.drain;
    if (this.lastBindingDisposition != null) {
      json[r'lastBindingDisposition'] = this.lastBindingDisposition;
    } else {
      json[r'lastBindingDisposition'] = null;
    }
    return json;
  }

  /// Returns a new [SharingBindingDeleteView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SharingBindingDeleteView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'bindingUid'), 'Required key "SharingBindingDeleteView[bindingUid]" is missing from JSON.');
        assert(json[r'bindingUid'] != null, 'Required key "SharingBindingDeleteView[bindingUid]" has a null value in JSON.');
        assert(json.containsKey(r'folderUid'), 'Required key "SharingBindingDeleteView[folderUid]" is missing from JSON.');
        assert(json[r'folderUid'] != null, 'Required key "SharingBindingDeleteView[folderUid]" has a null value in JSON.');
        assert(json.containsKey(r'drain'), 'Required key "SharingBindingDeleteView[drain]" is missing from JSON.');
        assert(json[r'drain'] != null, 'Required key "SharingBindingDeleteView[drain]" has a null value in JSON.');
        return true;
      }());

      return SharingBindingDeleteView(
        bindingUid: mapValueOfType<String>(json, r'bindingUid')!,
        folderUid: mapValueOfType<String>(json, r'folderUid')!,
        drain: SharingBindingDeleteViewDrain.fromJson(json[r'drain'])!,
        lastBindingDisposition: SharingBindingDeleteViewLastBindingDisposition.fromJson(json[r'lastBindingDisposition']),
      );
    }
    return null;
  }

  static List<SharingBindingDeleteView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingBindingDeleteView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingBindingDeleteView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SharingBindingDeleteView> mapFromJson(dynamic json) {
    final map = <String, SharingBindingDeleteView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SharingBindingDeleteView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SharingBindingDeleteView-objects as value to a dart map
  static Map<String, List<SharingBindingDeleteView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SharingBindingDeleteView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SharingBindingDeleteView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'bindingUid',
    'folderUid',
    'drain',
  };
}
