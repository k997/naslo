//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SelftestScheduleRequest {
  /// Returns a new [SelftestScheduleRequest] instance.
  SelftestScheduleRequest({
    required this.name,
    required this.dailyAtUtc,
  });

  String name;

  String dailyAtUtc;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SelftestScheduleRequest &&
    other.name == name &&
    other.dailyAtUtc == dailyAtUtc;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (name.hashCode) +
    (dailyAtUtc.hashCode);

  @override
  String toString() => 'SelftestScheduleRequest[name=$name, dailyAtUtc=$dailyAtUtc]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'name'] = this.name;
      json[r'dailyAtUtc'] = this.dailyAtUtc;
    return json;
  }

  /// Returns a new [SelftestScheduleRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SelftestScheduleRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'name'), 'Required key "SelftestScheduleRequest[name]" is missing from JSON.');
        assert(json[r'name'] != null, 'Required key "SelftestScheduleRequest[name]" has a null value in JSON.');
        assert(json.containsKey(r'dailyAtUtc'), 'Required key "SelftestScheduleRequest[dailyAtUtc]" is missing from JSON.');
        assert(json[r'dailyAtUtc'] != null, 'Required key "SelftestScheduleRequest[dailyAtUtc]" has a null value in JSON.');
        return true;
      }());

      return SelftestScheduleRequest(
        name: mapValueOfType<String>(json, r'name')!,
        dailyAtUtc: mapValueOfType<String>(json, r'dailyAtUtc')!,
      );
    }
    return null;
  }

  static List<SelftestScheduleRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SelftestScheduleRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SelftestScheduleRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SelftestScheduleRequest> mapFromJson(dynamic json) {
    final map = <String, SelftestScheduleRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SelftestScheduleRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SelftestScheduleRequest-objects as value to a dart map
  static Map<String, List<SelftestScheduleRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SelftestScheduleRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SelftestScheduleRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'name',
    'dailyAtUtc',
  };
}
