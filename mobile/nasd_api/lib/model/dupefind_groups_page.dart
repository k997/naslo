//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class DupefindGroupsPage {
  /// Returns a new [DupefindGroupsPage] instance.
  DupefindGroupsPage({
    this.groups = const [],
    this.nextCursor,
    required this.complete,
  });

  List<DupefindGroup> groups;

  /// 最后一组的 seq(十进制);穷尽页省略
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? nextCursor;

  bool complete;

  @override
  bool operator ==(Object other) => identical(this, other) || other is DupefindGroupsPage &&
    _deepEquality.equals(other.groups, groups) &&
    other.nextCursor == nextCursor &&
    other.complete == complete;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (groups.hashCode) +
    (nextCursor == null ? 0 : nextCursor!.hashCode) +
    (complete.hashCode);

  @override
  String toString() => 'DupefindGroupsPage[groups=$groups, nextCursor=$nextCursor, complete=$complete]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'groups'] = this.groups;
    if (this.nextCursor != null) {
      json[r'nextCursor'] = this.nextCursor;
    } else {
      json[r'nextCursor'] = null;
    }
      json[r'complete'] = this.complete;
    return json;
  }

  /// Returns a new [DupefindGroupsPage] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static DupefindGroupsPage? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'groups'), 'Required key "DupefindGroupsPage[groups]" is missing from JSON.');
        assert(json[r'groups'] != null, 'Required key "DupefindGroupsPage[groups]" has a null value in JSON.');
        assert(json.containsKey(r'complete'), 'Required key "DupefindGroupsPage[complete]" is missing from JSON.');
        assert(json[r'complete'] != null, 'Required key "DupefindGroupsPage[complete]" has a null value in JSON.');
        return true;
      }());

      return DupefindGroupsPage(
        groups: DupefindGroup.listFromJson(json[r'groups']),
        nextCursor: mapValueOfType<String>(json, r'nextCursor'),
        complete: mapValueOfType<bool>(json, r'complete')!,
      );
    }
    return null;
  }

  static List<DupefindGroupsPage> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <DupefindGroupsPage>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = DupefindGroupsPage.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, DupefindGroupsPage> mapFromJson(dynamic json) {
    final map = <String, DupefindGroupsPage>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = DupefindGroupsPage.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of DupefindGroupsPage-objects as value to a dart map
  static Map<String, List<DupefindGroupsPage>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<DupefindGroupsPage>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = DupefindGroupsPage.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'groups',
    'complete',
  };
}
