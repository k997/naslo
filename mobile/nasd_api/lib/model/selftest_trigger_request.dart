//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SelftestTriggerRequest {
  /// Returns a new [SelftestTriggerRequest] instance.
  SelftestTriggerRequest({
    required this.device,
    required this.kind,
  });

  String device;

  /// SMART 自检类型词(域冻结词表)
  String kind;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SelftestTriggerRequest &&
    other.device == device &&
    other.kind == kind;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (device.hashCode) +
    (kind.hashCode);

  @override
  String toString() => 'SelftestTriggerRequest[device=$device, kind=$kind]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'device'] = this.device;
      json[r'kind'] = this.kind;
    return json;
  }

  /// Returns a new [SelftestTriggerRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SelftestTriggerRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'device'), 'Required key "SelftestTriggerRequest[device]" is missing from JSON.');
        assert(json[r'device'] != null, 'Required key "SelftestTriggerRequest[device]" has a null value in JSON.');
        assert(json.containsKey(r'kind'), 'Required key "SelftestTriggerRequest[kind]" is missing from JSON.');
        assert(json[r'kind'] != null, 'Required key "SelftestTriggerRequest[kind]" has a null value in JSON.');
        return true;
      }());

      return SelftestTriggerRequest(
        device: mapValueOfType<String>(json, r'device')!,
        kind: mapValueOfType<String>(json, r'kind')!,
      );
    }
    return null;
  }

  static List<SelftestTriggerRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SelftestTriggerRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SelftestTriggerRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SelftestTriggerRequest> mapFromJson(dynamic json) {
    final map = <String, SelftestTriggerRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SelftestTriggerRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SelftestTriggerRequest-objects as value to a dart map
  static Map<String, List<SelftestTriggerRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SelftestTriggerRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SelftestTriggerRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'device',
    'kind',
  };
}
