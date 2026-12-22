//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class NetworkAddress {
  /// Returns a new [NetworkAddress] instance.
  NetworkAddress({
    required this.family,
    required this.cidr,
    required this.scope,
    required this.dynamic_,
    this.attrs = const [],
  });

  NetworkAddressFamilyEnum family;

  String cidr;

  String scope;

  bool dynamic_;

  List<String> attrs;

  @override
  bool operator ==(Object other) => identical(this, other) || other is NetworkAddress &&
    other.family == family &&
    other.cidr == cidr &&
    other.scope == scope &&
    other.dynamic_ == dynamic_ &&
    _deepEquality.equals(other.attrs, attrs);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (family.hashCode) +
    (cidr.hashCode) +
    (scope.hashCode) +
    (dynamic_.hashCode) +
    (attrs.hashCode);

  @override
  String toString() => 'NetworkAddress[family=$family, cidr=$cidr, scope=$scope, dynamic_=$dynamic_, attrs=$attrs]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'family'] = this.family;
      json[r'cidr'] = this.cidr;
      json[r'scope'] = this.scope;
      json[r'dynamic'] = this.dynamic_;
      json[r'attrs'] = this.attrs;
    return json;
  }

  /// Returns a new [NetworkAddress] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static NetworkAddress? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'family'), 'Required key "NetworkAddress[family]" is missing from JSON.');
        assert(json[r'family'] != null, 'Required key "NetworkAddress[family]" has a null value in JSON.');
        assert(json.containsKey(r'cidr'), 'Required key "NetworkAddress[cidr]" is missing from JSON.');
        assert(json[r'cidr'] != null, 'Required key "NetworkAddress[cidr]" has a null value in JSON.');
        assert(json.containsKey(r'scope'), 'Required key "NetworkAddress[scope]" is missing from JSON.');
        assert(json[r'scope'] != null, 'Required key "NetworkAddress[scope]" has a null value in JSON.');
        assert(json.containsKey(r'dynamic'), 'Required key "NetworkAddress[dynamic]" is missing from JSON.');
        assert(json[r'dynamic'] != null, 'Required key "NetworkAddress[dynamic]" has a null value in JSON.');
        return true;
      }());

      return NetworkAddress(
        family: NetworkAddressFamilyEnum.fromJson(json[r'family'])!,
        cidr: mapValueOfType<String>(json, r'cidr')!,
        scope: mapValueOfType<String>(json, r'scope')!,
        dynamic_: mapValueOfType<bool>(json, r'dynamic')!,
        attrs: json[r'attrs'] is Iterable
            ? (json[r'attrs'] as Iterable).cast<String>().toList(growable: false)
            : const [],
      );
    }
    return null;
  }

  static List<NetworkAddress> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <NetworkAddress>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = NetworkAddress.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, NetworkAddress> mapFromJson(dynamic json) {
    final map = <String, NetworkAddress>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = NetworkAddress.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of NetworkAddress-objects as value to a dart map
  static Map<String, List<NetworkAddress>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<NetworkAddress>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = NetworkAddress.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'family',
    'cidr',
    'scope',
    'dynamic',
  };
}


enum NetworkAddressFamilyEnum {
  inet._(r'inet'),
  inet6._(r'inet6'),
  ;

  /// Instantiate a new enum with the provided value.
  const NetworkAddressFamilyEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [NetworkAddressFamilyEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static NetworkAddressFamilyEnum? fromJson(dynamic value) => NetworkAddressFamilyEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [NetworkAddressFamilyEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<NetworkAddressFamilyEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <NetworkAddressFamilyEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = NetworkAddressFamilyEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [NetworkAddressFamilyEnum] to String,
/// and [decode] dynamic data back to [NetworkAddressFamilyEnum].
class NetworkAddressFamilyEnumTypeTransformer {
  factory NetworkAddressFamilyEnumTypeTransformer() => _instance ??= const NetworkAddressFamilyEnumTypeTransformer._();

  const NetworkAddressFamilyEnumTypeTransformer._();

  String encode(NetworkAddressFamilyEnum data) => data._value;

  /// Returns the instance of [NetworkAddressFamilyEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  NetworkAddressFamilyEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is NetworkAddressFamilyEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'inet': return NetworkAddressFamilyEnum.inet;
        case r'inet6': return NetworkAddressFamilyEnum.inet6;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static NetworkAddressFamilyEnumTypeTransformer? _instance;
}
