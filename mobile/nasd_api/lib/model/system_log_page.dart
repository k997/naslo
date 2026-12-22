//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SystemLogPage {
  /// Returns a new [SystemLogPage] instance.
  SystemLogPage({
    required this.scope,
    this.unit,
    this.entries = const [],
    required this.hasMore,
    this.nextUntil,
    required this.partial,
  });

  String scope;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? unit;

  List<SystemLogEntry> entries;

  bool hasMore;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? nextUntil;

  bool partial;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SystemLogPage &&
    other.scope == scope &&
    other.unit == unit &&
    _deepEquality.equals(other.entries, entries) &&
    other.hasMore == hasMore &&
    other.nextUntil == nextUntil &&
    other.partial == partial;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (scope.hashCode) +
    (unit == null ? 0 : unit!.hashCode) +
    (entries.hashCode) +
    (hasMore.hashCode) +
    (nextUntil == null ? 0 : nextUntil!.hashCode) +
    (partial.hashCode);

  @override
  String toString() => 'SystemLogPage[scope=$scope, unit=$unit, entries=$entries, hasMore=$hasMore, nextUntil=$nextUntil, partial=$partial]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'scope'] = this.scope;
    if (this.unit != null) {
      json[r'unit'] = this.unit;
    } else {
      json[r'unit'] = null;
    }
      json[r'entries'] = this.entries;
      json[r'hasMore'] = this.hasMore;
    if (this.nextUntil != null) {
      json[r'nextUntil'] = this.nextUntil;
    } else {
      json[r'nextUntil'] = null;
    }
      json[r'partial'] = this.partial;
    return json;
  }

  /// Returns a new [SystemLogPage] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SystemLogPage? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'scope'), 'Required key "SystemLogPage[scope]" is missing from JSON.');
        assert(json[r'scope'] != null, 'Required key "SystemLogPage[scope]" has a null value in JSON.');
        assert(json.containsKey(r'entries'), 'Required key "SystemLogPage[entries]" is missing from JSON.');
        assert(json[r'entries'] != null, 'Required key "SystemLogPage[entries]" has a null value in JSON.');
        assert(json.containsKey(r'hasMore'), 'Required key "SystemLogPage[hasMore]" is missing from JSON.');
        assert(json[r'hasMore'] != null, 'Required key "SystemLogPage[hasMore]" has a null value in JSON.');
        assert(json.containsKey(r'partial'), 'Required key "SystemLogPage[partial]" is missing from JSON.');
        assert(json[r'partial'] != null, 'Required key "SystemLogPage[partial]" has a null value in JSON.');
        return true;
      }());

      return SystemLogPage(
        scope: mapValueOfType<String>(json, r'scope')!,
        unit: mapValueOfType<String>(json, r'unit'),
        entries: SystemLogEntry.listFromJson(json[r'entries']),
        hasMore: mapValueOfType<bool>(json, r'hasMore')!,
        nextUntil: mapValueOfType<String>(json, r'nextUntil'),
        partial: mapValueOfType<bool>(json, r'partial')!,
      );
    }
    return null;
  }

  static List<SystemLogPage> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SystemLogPage>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SystemLogPage.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SystemLogPage> mapFromJson(dynamic json) {
    final map = <String, SystemLogPage>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SystemLogPage.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SystemLogPage-objects as value to a dart map
  static Map<String, List<SystemLogPage>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SystemLogPage>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SystemLogPage.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'scope',
    'entries',
    'hasMore',
    'partial',
  };
}
