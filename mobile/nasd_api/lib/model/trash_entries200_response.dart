//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class TrashEntries200Response {
  /// Returns a new [TrashEntries200Response] instance.
  TrashEntries200Response({
    this.entries = const [],
  });

  List<TrashEntry> entries;

  @override
  bool operator ==(Object other) => identical(this, other) || other is TrashEntries200Response &&
    _deepEquality.equals(other.entries, entries);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (entries.hashCode);

  @override
  String toString() => 'TrashEntries200Response[entries=$entries]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'entries'] = this.entries;
    return json;
  }

  /// Returns a new [TrashEntries200Response] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static TrashEntries200Response? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'entries'), 'Required key "TrashEntries200Response[entries]" is missing from JSON.');
        assert(json[r'entries'] != null, 'Required key "TrashEntries200Response[entries]" has a null value in JSON.');
        return true;
      }());

      return TrashEntries200Response(
        entries: TrashEntry.listFromJson(json[r'entries']),
      );
    }
    return null;
  }

  static List<TrashEntries200Response> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <TrashEntries200Response>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = TrashEntries200Response.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, TrashEntries200Response> mapFromJson(dynamic json) {
    final map = <String, TrashEntries200Response>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = TrashEntries200Response.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of TrashEntries200Response-objects as value to a dart map
  static Map<String, List<TrashEntries200Response>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<TrashEntries200Response>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = TrashEntries200Response.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'entries',
  };
}
