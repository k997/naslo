//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class CatalogEntriesResponse {
  /// Returns a new [CatalogEntriesResponse] instance.
  CatalogEntriesResponse({
    required this.sourceUid,
    this.entries = const [],
  });

  String sourceUid;

  List<CatalogEntryView> entries;

  @override
  bool operator ==(Object other) => identical(this, other) || other is CatalogEntriesResponse &&
    other.sourceUid == sourceUid &&
    _deepEquality.equals(other.entries, entries);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (sourceUid.hashCode) +
    (entries.hashCode);

  @override
  String toString() => 'CatalogEntriesResponse[sourceUid=$sourceUid, entries=$entries]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'sourceUid'] = this.sourceUid;
      json[r'entries'] = this.entries;
    return json;
  }

  /// Returns a new [CatalogEntriesResponse] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static CatalogEntriesResponse? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'sourceUid'), 'Required key "CatalogEntriesResponse[sourceUid]" is missing from JSON.');
        assert(json[r'sourceUid'] != null, 'Required key "CatalogEntriesResponse[sourceUid]" has a null value in JSON.');
        assert(json.containsKey(r'entries'), 'Required key "CatalogEntriesResponse[entries]" is missing from JSON.');
        assert(json[r'entries'] != null, 'Required key "CatalogEntriesResponse[entries]" has a null value in JSON.');
        return true;
      }());

      return CatalogEntriesResponse(
        sourceUid: mapValueOfType<String>(json, r'sourceUid')!,
        entries: CatalogEntryView.listFromJson(json[r'entries']),
      );
    }
    return null;
  }

  static List<CatalogEntriesResponse> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <CatalogEntriesResponse>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = CatalogEntriesResponse.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, CatalogEntriesResponse> mapFromJson(dynamic json) {
    final map = <String, CatalogEntriesResponse>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = CatalogEntriesResponse.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of CatalogEntriesResponse-objects as value to a dart map
  static Map<String, List<CatalogEntriesResponse>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<CatalogEntriesResponse>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = CatalogEntriesResponse.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'sourceUid',
    'entries',
  };
}
