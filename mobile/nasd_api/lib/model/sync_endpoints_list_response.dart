//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SyncEndpointsListResponse {
  /// Returns a new [SyncEndpointsListResponse] instance.
  SyncEndpointsListResponse({
    this.endpoints = const [],
  });

  List<SyncEndpointView> endpoints;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SyncEndpointsListResponse &&
    _deepEquality.equals(other.endpoints, endpoints);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (endpoints.hashCode);

  @override
  String toString() => 'SyncEndpointsListResponse[endpoints=$endpoints]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'endpoints'] = this.endpoints;
    return json;
  }

  /// Returns a new [SyncEndpointsListResponse] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SyncEndpointsListResponse? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'endpoints'), 'Required key "SyncEndpointsListResponse[endpoints]" is missing from JSON.');
        assert(json[r'endpoints'] != null, 'Required key "SyncEndpointsListResponse[endpoints]" has a null value in JSON.');
        return true;
      }());

      return SyncEndpointsListResponse(
        endpoints: SyncEndpointView.listFromJson(json[r'endpoints']),
      );
    }
    return null;
  }

  static List<SyncEndpointsListResponse> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SyncEndpointsListResponse>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SyncEndpointsListResponse.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SyncEndpointsListResponse> mapFromJson(dynamic json) {
    final map = <String, SyncEndpointsListResponse>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SyncEndpointsListResponse.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SyncEndpointsListResponse-objects as value to a dart map
  static Map<String, List<SyncEndpointsListResponse>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SyncEndpointsListResponse>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SyncEndpointsListResponse.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'endpoints',
  };
}
