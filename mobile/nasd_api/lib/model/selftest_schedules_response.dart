//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SelftestSchedulesResponse {
  /// Returns a new [SelftestSchedulesResponse] instance.
  SelftestSchedulesResponse({
    this.schedules = const [],
  });

  List<SelftestScheduleView> schedules;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SelftestSchedulesResponse &&
    _deepEquality.equals(other.schedules, schedules);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (schedules.hashCode);

  @override
  String toString() => 'SelftestSchedulesResponse[schedules=$schedules]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'schedules'] = this.schedules;
    return json;
  }

  /// Returns a new [SelftestSchedulesResponse] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SelftestSchedulesResponse? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'schedules'), 'Required key "SelftestSchedulesResponse[schedules]" is missing from JSON.');
        assert(json[r'schedules'] != null, 'Required key "SelftestSchedulesResponse[schedules]" has a null value in JSON.');
        return true;
      }());

      return SelftestSchedulesResponse(
        schedules: SelftestScheduleView.listFromJson(json[r'schedules']),
      );
    }
    return null;
  }

  static List<SelftestSchedulesResponse> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SelftestSchedulesResponse>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SelftestSchedulesResponse.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SelftestSchedulesResponse> mapFromJson(dynamic json) {
    final map = <String, SelftestSchedulesResponse>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SelftestSchedulesResponse.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SelftestSchedulesResponse-objects as value to a dart map
  static Map<String, List<SelftestSchedulesResponse>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SelftestSchedulesResponse>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SelftestSchedulesResponse.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'schedules',
  };
}
