//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SharingS3GatewayL2 {
  /// Returns a new [SharingS3GatewayL2] instance.
  SharingS3GatewayL2({
    required this.outcome,
    this.detail,
    this.probes = const [],
  });

  /// Unknown = 探测通道没产结果(不可观察 ≠ 不在服务)
  SharingS3GatewayL2OutcomeEnum outcome;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? detail;

  List<SharingS3GatewayBucketProbe> probes;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SharingS3GatewayL2 &&
    other.outcome == outcome &&
    other.detail == detail &&
    _deepEquality.equals(other.probes, probes);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (outcome.hashCode) +
    (detail == null ? 0 : detail!.hashCode) +
    (probes.hashCode);

  @override
  String toString() => 'SharingS3GatewayL2[outcome=$outcome, detail=$detail, probes=$probes]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'outcome'] = this.outcome;
    if (this.detail != null) {
      json[r'detail'] = this.detail;
    } else {
      json[r'detail'] = null;
    }
      json[r'probes'] = this.probes;
    return json;
  }

  /// Returns a new [SharingS3GatewayL2] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SharingS3GatewayL2? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'outcome'), 'Required key "SharingS3GatewayL2[outcome]" is missing from JSON.');
        assert(json[r'outcome'] != null, 'Required key "SharingS3GatewayL2[outcome]" has a null value in JSON.');
        return true;
      }());

      return SharingS3GatewayL2(
        outcome: SharingS3GatewayL2OutcomeEnum.fromJson(json[r'outcome'])!,
        detail: mapValueOfType<String>(json, r'detail'),
        probes: SharingS3GatewayBucketProbe.listFromJson(json[r'probes']),
      );
    }
    return null;
  }

  static List<SharingS3GatewayL2> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingS3GatewayL2>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingS3GatewayL2.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SharingS3GatewayL2> mapFromJson(dynamic json) {
    final map = <String, SharingS3GatewayL2>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SharingS3GatewayL2.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SharingS3GatewayL2-objects as value to a dart map
  static Map<String, List<SharingS3GatewayL2>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SharingS3GatewayL2>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SharingS3GatewayL2.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'outcome',
  };
}

/// Unknown = 探测通道没产结果(不可观察 ≠ 不在服务)
enum SharingS3GatewayL2OutcomeEnum {
  served._(r'Served'),
  notServed._(r'NotServed'),
  unknown._(r'Unknown'),
  ;

  /// Instantiate a new enum with the provided value.
  const SharingS3GatewayL2OutcomeEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [SharingS3GatewayL2OutcomeEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static SharingS3GatewayL2OutcomeEnum? fromJson(dynamic value) => SharingS3GatewayL2OutcomeEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [SharingS3GatewayL2OutcomeEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<SharingS3GatewayL2OutcomeEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingS3GatewayL2OutcomeEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingS3GatewayL2OutcomeEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [SharingS3GatewayL2OutcomeEnum] to String,
/// and [decode] dynamic data back to [SharingS3GatewayL2OutcomeEnum].
class SharingS3GatewayL2OutcomeEnumTypeTransformer {
  factory SharingS3GatewayL2OutcomeEnumTypeTransformer() => _instance ??= const SharingS3GatewayL2OutcomeEnumTypeTransformer._();

  const SharingS3GatewayL2OutcomeEnumTypeTransformer._();

  String encode(SharingS3GatewayL2OutcomeEnum data) => data._value;

  /// Returns the instance of [SharingS3GatewayL2OutcomeEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  SharingS3GatewayL2OutcomeEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is SharingS3GatewayL2OutcomeEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'Served': return SharingS3GatewayL2OutcomeEnum.served;
        case r'NotServed': return SharingS3GatewayL2OutcomeEnum.notServed;
        case r'Unknown': return SharingS3GatewayL2OutcomeEnum.unknown;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static SharingS3GatewayL2OutcomeEnumTypeTransformer? _instance;
}
