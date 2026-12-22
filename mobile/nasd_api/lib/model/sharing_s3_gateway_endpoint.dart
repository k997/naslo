//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SharingS3GatewayEndpoint {
  /// Returns a new [SharingS3GatewayEndpoint] instance.
  SharingS3GatewayEndpoint({
    required this.address,
    required this.port,
    this.trusted,
  });

  String address;

  int port;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  bool? trusted;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SharingS3GatewayEndpoint &&
    other.address == address &&
    other.port == port &&
    other.trusted == trusted;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (address.hashCode) +
    (port.hashCode) +
    (trusted == null ? 0 : trusted!.hashCode);

  @override
  String toString() => 'SharingS3GatewayEndpoint[address=$address, port=$port, trusted=$trusted]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'address'] = this.address;
      json[r'port'] = this.port;
    if (this.trusted != null) {
      json[r'trusted'] = this.trusted;
    } else {
      json[r'trusted'] = null;
    }
    return json;
  }

  /// Returns a new [SharingS3GatewayEndpoint] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SharingS3GatewayEndpoint? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'address'), 'Required key "SharingS3GatewayEndpoint[address]" is missing from JSON.');
        assert(json[r'address'] != null, 'Required key "SharingS3GatewayEndpoint[address]" has a null value in JSON.');
        assert(json.containsKey(r'port'), 'Required key "SharingS3GatewayEndpoint[port]" is missing from JSON.');
        assert(json[r'port'] != null, 'Required key "SharingS3GatewayEndpoint[port]" has a null value in JSON.');
        return true;
      }());

      return SharingS3GatewayEndpoint(
        address: mapValueOfType<String>(json, r'address')!,
        port: mapValueOfType<int>(json, r'port')!,
        trusted: mapValueOfType<bool>(json, r'trusted'),
      );
    }
    return null;
  }

  static List<SharingS3GatewayEndpoint> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingS3GatewayEndpoint>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingS3GatewayEndpoint.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SharingS3GatewayEndpoint> mapFromJson(dynamic json) {
    final map = <String, SharingS3GatewayEndpoint>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SharingS3GatewayEndpoint.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SharingS3GatewayEndpoint-objects as value to a dart map
  static Map<String, List<SharingS3GatewayEndpoint>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SharingS3GatewayEndpoint>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SharingS3GatewayEndpoint.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'address',
    'port',
  };
}
