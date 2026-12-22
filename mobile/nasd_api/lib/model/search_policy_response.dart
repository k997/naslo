//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SearchPolicyResponse {
  /// Returns a new [SearchPolicyResponse] instance.
  SearchPolicyResponse({
    required this.folderUid,
    required this.enabled,
  });

  String folderUid;

  bool enabled;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SearchPolicyResponse &&
    other.folderUid == folderUid &&
    other.enabled == enabled;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (folderUid.hashCode) +
    (enabled.hashCode);

  @override
  String toString() => 'SearchPolicyResponse[folderUid=$folderUid, enabled=$enabled]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'folderUid'] = this.folderUid;
      json[r'enabled'] = this.enabled;
    return json;
  }

  /// Returns a new [SearchPolicyResponse] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SearchPolicyResponse? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'folderUid'), 'Required key "SearchPolicyResponse[folderUid]" is missing from JSON.');
        assert(json[r'folderUid'] != null, 'Required key "SearchPolicyResponse[folderUid]" has a null value in JSON.');
        assert(json.containsKey(r'enabled'), 'Required key "SearchPolicyResponse[enabled]" is missing from JSON.');
        assert(json[r'enabled'] != null, 'Required key "SearchPolicyResponse[enabled]" has a null value in JSON.');
        return true;
      }());

      return SearchPolicyResponse(
        folderUid: mapValueOfType<String>(json, r'folderUid')!,
        enabled: mapValueOfType<bool>(json, r'enabled')!,
      );
    }
    return null;
  }

  static List<SearchPolicyResponse> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SearchPolicyResponse>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SearchPolicyResponse.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SearchPolicyResponse> mapFromJson(dynamic json) {
    final map = <String, SearchPolicyResponse>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SearchPolicyResponse.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SearchPolicyResponse-objects as value to a dart map
  static Map<String, List<SearchPolicyResponse>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SearchPolicyResponse>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SearchPolicyResponse.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'folderUid',
    'enabled',
  };
}
