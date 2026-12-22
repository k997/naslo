//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SharingS3GatewayBucketProbe {
  /// Returns a new [SharingS3GatewayBucketProbe] instance.
  SharingS3GatewayBucketProbe({
    required this.bucket,
    required this.verdict,
    this.present,
    this.policyMatch,
    this.detail,
  });

  String bucket;

  SharingS3GatewayBucketProbeVerdictEnum verdict;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? present;

  SharingS3GatewayBucketProbePolicyMatchEnum? policyMatch;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? detail;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SharingS3GatewayBucketProbe &&
    other.bucket == bucket &&
    other.verdict == verdict &&
    other.present == present &&
    other.policyMatch == policyMatch &&
    other.detail == detail;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (bucket.hashCode) +
    (verdict.hashCode) +
    (present == null ? 0 : present!.hashCode) +
    (policyMatch == null ? 0 : policyMatch!.hashCode) +
    (detail == null ? 0 : detail!.hashCode);

  @override
  String toString() => 'SharingS3GatewayBucketProbe[bucket=$bucket, verdict=$verdict, present=$present, policyMatch=$policyMatch, detail=$detail]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'bucket'] = this.bucket;
      json[r'verdict'] = this.verdict;
    if (this.present != null) {
      json[r'present'] = this.present;
    } else {
      json[r'present'] = null;
    }
    if (this.policyMatch != null) {
      json[r'policyMatch'] = this.policyMatch;
    } else {
      json[r'policyMatch'] = null;
    }
    if (this.detail != null) {
      json[r'detail'] = this.detail;
    } else {
      json[r'detail'] = null;
    }
    return json;
  }

  /// Returns a new [SharingS3GatewayBucketProbe] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SharingS3GatewayBucketProbe? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'bucket'), 'Required key "SharingS3GatewayBucketProbe[bucket]" is missing from JSON.');
        assert(json[r'bucket'] != null, 'Required key "SharingS3GatewayBucketProbe[bucket]" has a null value in JSON.');
        assert(json.containsKey(r'verdict'), 'Required key "SharingS3GatewayBucketProbe[verdict]" is missing from JSON.');
        assert(json[r'verdict'] != null, 'Required key "SharingS3GatewayBucketProbe[verdict]" has a null value in JSON.');
        return true;
      }());

      return SharingS3GatewayBucketProbe(
        bucket: mapValueOfType<String>(json, r'bucket')!,
        verdict: SharingS3GatewayBucketProbeVerdictEnum.fromJson(json[r'verdict'])!,
        present: mapValueOfType<String>(json, r'present'),
        policyMatch: SharingS3GatewayBucketProbePolicyMatchEnum.fromJson(json[r'policyMatch']),
        detail: mapValueOfType<String>(json, r'detail'),
      );
    }
    return null;
  }

  static List<SharingS3GatewayBucketProbe> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingS3GatewayBucketProbe>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingS3GatewayBucketProbe.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SharingS3GatewayBucketProbe> mapFromJson(dynamic json) {
    final map = <String, SharingS3GatewayBucketProbe>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SharingS3GatewayBucketProbe.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SharingS3GatewayBucketProbe-objects as value to a dart map
  static Map<String, List<SharingS3GatewayBucketProbe>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SharingS3GatewayBucketProbe>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SharingS3GatewayBucketProbe.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'bucket',
    'verdict',
  };
}


enum SharingS3GatewayBucketProbeVerdictEnum {
  positive._(r'positive'),
  undecided._(r'undecided'),
  negative._(r'negative'),
  ;

  /// Instantiate a new enum with the provided value.
  const SharingS3GatewayBucketProbeVerdictEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [SharingS3GatewayBucketProbeVerdictEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static SharingS3GatewayBucketProbeVerdictEnum? fromJson(dynamic value) => SharingS3GatewayBucketProbeVerdictEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [SharingS3GatewayBucketProbeVerdictEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<SharingS3GatewayBucketProbeVerdictEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingS3GatewayBucketProbeVerdictEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingS3GatewayBucketProbeVerdictEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [SharingS3GatewayBucketProbeVerdictEnum] to String,
/// and [decode] dynamic data back to [SharingS3GatewayBucketProbeVerdictEnum].
class SharingS3GatewayBucketProbeVerdictEnumTypeTransformer {
  factory SharingS3GatewayBucketProbeVerdictEnumTypeTransformer() => _instance ??= const SharingS3GatewayBucketProbeVerdictEnumTypeTransformer._();

  const SharingS3GatewayBucketProbeVerdictEnumTypeTransformer._();

  String encode(SharingS3GatewayBucketProbeVerdictEnum data) => data._value;

  /// Returns the instance of [SharingS3GatewayBucketProbeVerdictEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  SharingS3GatewayBucketProbeVerdictEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is SharingS3GatewayBucketProbeVerdictEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'positive': return SharingS3GatewayBucketProbeVerdictEnum.positive;
        case r'undecided': return SharingS3GatewayBucketProbeVerdictEnum.undecided;
        case r'negative': return SharingS3GatewayBucketProbeVerdictEnum.negative;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static SharingS3GatewayBucketProbeVerdictEnumTypeTransformer? _instance;
}



enum SharingS3GatewayBucketProbePolicyMatchEnum {
  equal._(r'equal'),
  drifted._(r'drifted'),
  absentAsDeclared._(r'absent-as-declared'),
  presentButUndeclared._(r'present-but-undeclared'),
  undecided._(r'undecided'),
  ;

  /// Instantiate a new enum with the provided value.
  const SharingS3GatewayBucketProbePolicyMatchEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [SharingS3GatewayBucketProbePolicyMatchEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static SharingS3GatewayBucketProbePolicyMatchEnum? fromJson(dynamic value) => SharingS3GatewayBucketProbePolicyMatchEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [SharingS3GatewayBucketProbePolicyMatchEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<SharingS3GatewayBucketProbePolicyMatchEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingS3GatewayBucketProbePolicyMatchEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingS3GatewayBucketProbePolicyMatchEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [SharingS3GatewayBucketProbePolicyMatchEnum] to String,
/// and [decode] dynamic data back to [SharingS3GatewayBucketProbePolicyMatchEnum].
class SharingS3GatewayBucketProbePolicyMatchEnumTypeTransformer {
  factory SharingS3GatewayBucketProbePolicyMatchEnumTypeTransformer() => _instance ??= const SharingS3GatewayBucketProbePolicyMatchEnumTypeTransformer._();

  const SharingS3GatewayBucketProbePolicyMatchEnumTypeTransformer._();

  String encode(SharingS3GatewayBucketProbePolicyMatchEnum data) => data._value;

  /// Returns the instance of [SharingS3GatewayBucketProbePolicyMatchEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  SharingS3GatewayBucketProbePolicyMatchEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is SharingS3GatewayBucketProbePolicyMatchEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'equal': return SharingS3GatewayBucketProbePolicyMatchEnum.equal;
        case r'drifted': return SharingS3GatewayBucketProbePolicyMatchEnum.drifted;
        case r'absent-as-declared': return SharingS3GatewayBucketProbePolicyMatchEnum.absentAsDeclared;
        case r'present-but-undeclared': return SharingS3GatewayBucketProbePolicyMatchEnum.presentButUndeclared;
        case r'undecided': return SharingS3GatewayBucketProbePolicyMatchEnum.undecided;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static SharingS3GatewayBucketProbePolicyMatchEnumTypeTransformer? _instance;
}
