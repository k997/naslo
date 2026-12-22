//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class NetworkPreview200Response {
  /// Returns a new [NetworkPreview200Response] instance.
  NetworkPreview200Response({
    required this.preview,
  });

  NetworkPreview preview;

  @override
  bool operator ==(Object other) => identical(this, other) || other is NetworkPreview200Response &&
    other.preview == preview;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (preview.hashCode);

  @override
  String toString() => 'NetworkPreview200Response[preview=$preview]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'preview'] = this.preview;
    return json;
  }

  /// Returns a new [NetworkPreview200Response] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static NetworkPreview200Response? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'preview'), 'Required key "NetworkPreview200Response[preview]" is missing from JSON.');
        assert(json[r'preview'] != null, 'Required key "NetworkPreview200Response[preview]" has a null value in JSON.');
        return true;
      }());

      return NetworkPreview200Response(
        preview: NetworkPreview.fromJson(json[r'preview'])!,
      );
    }
    return null;
  }

  static List<NetworkPreview200Response> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <NetworkPreview200Response>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = NetworkPreview200Response.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, NetworkPreview200Response> mapFromJson(dynamic json) {
    final map = <String, NetworkPreview200Response>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = NetworkPreview200Response.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of NetworkPreview200Response-objects as value to a dart map
  static Map<String, List<NetworkPreview200Response>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<NetworkPreview200Response>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = NetworkPreview200Response.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'preview',
  };
}
