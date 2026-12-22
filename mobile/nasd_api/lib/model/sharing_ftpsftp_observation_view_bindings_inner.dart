//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SharingFTPSFTPObservationViewBindingsInner {
  /// Returns a new [SharingFTPSFTPObservationViewBindingsInner] instance.
  SharingFTPSFTPObservationViewBindingsInner({
    required this.protocol,
    required this.address,
    required this.port,
    required this.outcome,
    this.detail,
  });

  SharingFTPSFTPObservationViewBindingsInnerProtocolEnum protocol;

  String address;

  int port;

  /// Unknown = 证据没赚到(超时/空读/implicit-TLS 沉默)
  SharingFTPSFTPObservationViewBindingsInnerOutcomeEnum outcome;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? detail;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SharingFTPSFTPObservationViewBindingsInner &&
    other.protocol == protocol &&
    other.address == address &&
    other.port == port &&
    other.outcome == outcome &&
    other.detail == detail;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (protocol.hashCode) +
    (address.hashCode) +
    (port.hashCode) +
    (outcome.hashCode) +
    (detail == null ? 0 : detail!.hashCode);

  @override
  String toString() => 'SharingFTPSFTPObservationViewBindingsInner[protocol=$protocol, address=$address, port=$port, outcome=$outcome, detail=$detail]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'protocol'] = this.protocol;
      json[r'address'] = this.address;
      json[r'port'] = this.port;
      json[r'outcome'] = this.outcome;
    if (this.detail != null) {
      json[r'detail'] = this.detail;
    } else {
      json[r'detail'] = null;
    }
    return json;
  }

  /// Returns a new [SharingFTPSFTPObservationViewBindingsInner] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SharingFTPSFTPObservationViewBindingsInner? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'protocol'), 'Required key "SharingFTPSFTPObservationViewBindingsInner[protocol]" is missing from JSON.');
        assert(json[r'protocol'] != null, 'Required key "SharingFTPSFTPObservationViewBindingsInner[protocol]" has a null value in JSON.');
        assert(json.containsKey(r'address'), 'Required key "SharingFTPSFTPObservationViewBindingsInner[address]" is missing from JSON.');
        assert(json[r'address'] != null, 'Required key "SharingFTPSFTPObservationViewBindingsInner[address]" has a null value in JSON.');
        assert(json.containsKey(r'port'), 'Required key "SharingFTPSFTPObservationViewBindingsInner[port]" is missing from JSON.');
        assert(json[r'port'] != null, 'Required key "SharingFTPSFTPObservationViewBindingsInner[port]" has a null value in JSON.');
        assert(json.containsKey(r'outcome'), 'Required key "SharingFTPSFTPObservationViewBindingsInner[outcome]" is missing from JSON.');
        assert(json[r'outcome'] != null, 'Required key "SharingFTPSFTPObservationViewBindingsInner[outcome]" has a null value in JSON.');
        return true;
      }());

      return SharingFTPSFTPObservationViewBindingsInner(
        protocol: SharingFTPSFTPObservationViewBindingsInnerProtocolEnum.fromJson(json[r'protocol'])!,
        address: mapValueOfType<String>(json, r'address')!,
        port: mapValueOfType<int>(json, r'port')!,
        outcome: SharingFTPSFTPObservationViewBindingsInnerOutcomeEnum.fromJson(json[r'outcome'])!,
        detail: mapValueOfType<String>(json, r'detail'),
      );
    }
    return null;
  }

  static List<SharingFTPSFTPObservationViewBindingsInner> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingFTPSFTPObservationViewBindingsInner>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingFTPSFTPObservationViewBindingsInner.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SharingFTPSFTPObservationViewBindingsInner> mapFromJson(dynamic json) {
    final map = <String, SharingFTPSFTPObservationViewBindingsInner>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SharingFTPSFTPObservationViewBindingsInner.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SharingFTPSFTPObservationViewBindingsInner-objects as value to a dart map
  static Map<String, List<SharingFTPSFTPObservationViewBindingsInner>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SharingFTPSFTPObservationViewBindingsInner>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SharingFTPSFTPObservationViewBindingsInner.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'protocol',
    'address',
    'port',
    'outcome',
  };
}


enum SharingFTPSFTPObservationViewBindingsInnerProtocolEnum {
  SFTP._(r'SFTP'),
  FTP._(r'FTP'),
  ;

  /// Instantiate a new enum with the provided value.
  const SharingFTPSFTPObservationViewBindingsInnerProtocolEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [SharingFTPSFTPObservationViewBindingsInnerProtocolEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static SharingFTPSFTPObservationViewBindingsInnerProtocolEnum? fromJson(dynamic value) => SharingFTPSFTPObservationViewBindingsInnerProtocolEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [SharingFTPSFTPObservationViewBindingsInnerProtocolEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<SharingFTPSFTPObservationViewBindingsInnerProtocolEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingFTPSFTPObservationViewBindingsInnerProtocolEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingFTPSFTPObservationViewBindingsInnerProtocolEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [SharingFTPSFTPObservationViewBindingsInnerProtocolEnum] to String,
/// and [decode] dynamic data back to [SharingFTPSFTPObservationViewBindingsInnerProtocolEnum].
class SharingFTPSFTPObservationViewBindingsInnerProtocolEnumTypeTransformer {
  factory SharingFTPSFTPObservationViewBindingsInnerProtocolEnumTypeTransformer() => _instance ??= const SharingFTPSFTPObservationViewBindingsInnerProtocolEnumTypeTransformer._();

  const SharingFTPSFTPObservationViewBindingsInnerProtocolEnumTypeTransformer._();

  String encode(SharingFTPSFTPObservationViewBindingsInnerProtocolEnum data) => data._value;

  /// Returns the instance of [SharingFTPSFTPObservationViewBindingsInnerProtocolEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  SharingFTPSFTPObservationViewBindingsInnerProtocolEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is SharingFTPSFTPObservationViewBindingsInnerProtocolEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'SFTP': return SharingFTPSFTPObservationViewBindingsInnerProtocolEnum.SFTP;
        case r'FTP': return SharingFTPSFTPObservationViewBindingsInnerProtocolEnum.FTP;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static SharingFTPSFTPObservationViewBindingsInnerProtocolEnumTypeTransformer? _instance;
}


/// Unknown = 证据没赚到(超时/空读/implicit-TLS 沉默)
enum SharingFTPSFTPObservationViewBindingsInnerOutcomeEnum {
  served._(r'Served'),
  notServed._(r'NotServed'),
  unknown._(r'Unknown'),
  ;

  /// Instantiate a new enum with the provided value.
  const SharingFTPSFTPObservationViewBindingsInnerOutcomeEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [SharingFTPSFTPObservationViewBindingsInnerOutcomeEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static SharingFTPSFTPObservationViewBindingsInnerOutcomeEnum? fromJson(dynamic value) => SharingFTPSFTPObservationViewBindingsInnerOutcomeEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [SharingFTPSFTPObservationViewBindingsInnerOutcomeEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<SharingFTPSFTPObservationViewBindingsInnerOutcomeEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingFTPSFTPObservationViewBindingsInnerOutcomeEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingFTPSFTPObservationViewBindingsInnerOutcomeEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [SharingFTPSFTPObservationViewBindingsInnerOutcomeEnum] to String,
/// and [decode] dynamic data back to [SharingFTPSFTPObservationViewBindingsInnerOutcomeEnum].
class SharingFTPSFTPObservationViewBindingsInnerOutcomeEnumTypeTransformer {
  factory SharingFTPSFTPObservationViewBindingsInnerOutcomeEnumTypeTransformer() => _instance ??= const SharingFTPSFTPObservationViewBindingsInnerOutcomeEnumTypeTransformer._();

  const SharingFTPSFTPObservationViewBindingsInnerOutcomeEnumTypeTransformer._();

  String encode(SharingFTPSFTPObservationViewBindingsInnerOutcomeEnum data) => data._value;

  /// Returns the instance of [SharingFTPSFTPObservationViewBindingsInnerOutcomeEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  SharingFTPSFTPObservationViewBindingsInnerOutcomeEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is SharingFTPSFTPObservationViewBindingsInnerOutcomeEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'Served': return SharingFTPSFTPObservationViewBindingsInnerOutcomeEnum.served;
        case r'NotServed': return SharingFTPSFTPObservationViewBindingsInnerOutcomeEnum.notServed;
        case r'Unknown': return SharingFTPSFTPObservationViewBindingsInnerOutcomeEnum.unknown;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static SharingFTPSFTPObservationViewBindingsInnerOutcomeEnumTypeTransformer? _instance;
}
