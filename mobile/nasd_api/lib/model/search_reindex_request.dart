//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SearchReindexRequest {
  /// Returns a new [SearchReindexRequest] instance.
  SearchReindexRequest({
    this.folderUid,
  });

  /// 缺省 = 全部启用策略的 folder
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? folderUid;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SearchReindexRequest &&
    other.folderUid == folderUid;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (folderUid == null ? 0 : folderUid!.hashCode);

  @override
  String toString() => 'SearchReindexRequest[folderUid=$folderUid]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
    if (this.folderUid != null) {
      json[r'folderUid'] = this.folderUid;
    } else {
      json[r'folderUid'] = null;
    }
    return json;
  }

  /// Returns a new [SearchReindexRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SearchReindexRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        return true;
      }());

      return SearchReindexRequest(
        folderUid: mapValueOfType<String>(json, r'folderUid'),
      );
    }
    return null;
  }

  static List<SearchReindexRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SearchReindexRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SearchReindexRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SearchReindexRequest> mapFromJson(dynamic json) {
    final map = <String, SearchReindexRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SearchReindexRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SearchReindexRequest-objects as value to a dart map
  static Map<String, List<SearchReindexRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SearchReindexRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SearchReindexRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
  };
}
