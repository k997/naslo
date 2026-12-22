//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SharingBindingsResponse {
  /// Returns a new [SharingBindingsResponse] instance.
  SharingBindingsResponse({
    required this.folderUid,
    this.bindings = const [],
  });

  String folderUid;

  List<SharingBindingView> bindings;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SharingBindingsResponse &&
    other.folderUid == folderUid &&
    _deepEquality.equals(other.bindings, bindings);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (folderUid.hashCode) +
    (bindings.hashCode);

  @override
  String toString() => 'SharingBindingsResponse[folderUid=$folderUid, bindings=$bindings]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'folderUid'] = this.folderUid;
      json[r'bindings'] = this.bindings;
    return json;
  }

  /// Returns a new [SharingBindingsResponse] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SharingBindingsResponse? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'folderUid'), 'Required key "SharingBindingsResponse[folderUid]" is missing from JSON.');
        assert(json[r'folderUid'] != null, 'Required key "SharingBindingsResponse[folderUid]" has a null value in JSON.');
        assert(json.containsKey(r'bindings'), 'Required key "SharingBindingsResponse[bindings]" is missing from JSON.');
        assert(json[r'bindings'] != null, 'Required key "SharingBindingsResponse[bindings]" has a null value in JSON.');
        return true;
      }());

      return SharingBindingsResponse(
        folderUid: mapValueOfType<String>(json, r'folderUid')!,
        bindings: SharingBindingView.listFromJson(json[r'bindings']),
      );
    }
    return null;
  }

  static List<SharingBindingsResponse> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingBindingsResponse>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingBindingsResponse.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SharingBindingsResponse> mapFromJson(dynamic json) {
    final map = <String, SharingBindingsResponse>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SharingBindingsResponse.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SharingBindingsResponse-objects as value to a dart map
  static Map<String, List<SharingBindingsResponse>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SharingBindingsResponse>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SharingBindingsResponse.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'folderUid',
    'bindings',
  };
}
