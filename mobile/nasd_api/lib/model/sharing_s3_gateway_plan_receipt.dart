//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SharingS3GatewayPlanReceipt {
  /// Returns a new [SharingS3GatewayPlanReceipt] instance.
  SharingS3GatewayPlanReceipt({
    required this.state,
    required this.loadKnown,
    this.addr,
    this.planDigest,
    this.detail,
    this.evidence,
  });

  SharingS3GatewayPlanReceiptStateEnum state;

  bool loadKnown;

  /// 网关 S3 端点 base URL(未启动时缺席)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? addr;

  /// 提交后写后读回的落盘 digest(调用方的下一个基线;读失败如实缺席)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? planDigest;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? detail;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  SharingS3GatewayEvidence? evidence;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SharingS3GatewayPlanReceipt &&
    other.state == state &&
    other.loadKnown == loadKnown &&
    other.addr == addr &&
    other.planDigest == planDigest &&
    other.detail == detail &&
    other.evidence == evidence;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (state.hashCode) +
    (loadKnown.hashCode) +
    (addr == null ? 0 : addr!.hashCode) +
    (planDigest == null ? 0 : planDigest!.hashCode) +
    (detail == null ? 0 : detail!.hashCode) +
    (evidence == null ? 0 : evidence!.hashCode);

  @override
  String toString() => 'SharingS3GatewayPlanReceipt[state=$state, loadKnown=$loadKnown, addr=$addr, planDigest=$planDigest, detail=$detail, evidence=$evidence]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'state'] = this.state;
      json[r'loadKnown'] = this.loadKnown;
    if (this.addr != null) {
      json[r'addr'] = this.addr;
    } else {
      json[r'addr'] = null;
    }
    if (this.planDigest != null) {
      json[r'planDigest'] = this.planDigest;
    } else {
      json[r'planDigest'] = null;
    }
    if (this.detail != null) {
      json[r'detail'] = this.detail;
    } else {
      json[r'detail'] = null;
    }
    if (this.evidence != null) {
      json[r'evidence'] = this.evidence;
    } else {
      json[r'evidence'] = null;
    }
    return json;
  }

  /// Returns a new [SharingS3GatewayPlanReceipt] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SharingS3GatewayPlanReceipt? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'state'), 'Required key "SharingS3GatewayPlanReceipt[state]" is missing from JSON.');
        assert(json[r'state'] != null, 'Required key "SharingS3GatewayPlanReceipt[state]" has a null value in JSON.');
        assert(json.containsKey(r'loadKnown'), 'Required key "SharingS3GatewayPlanReceipt[loadKnown]" is missing from JSON.');
        assert(json[r'loadKnown'] != null, 'Required key "SharingS3GatewayPlanReceipt[loadKnown]" has a null value in JSON.');
        return true;
      }());

      return SharingS3GatewayPlanReceipt(
        state: SharingS3GatewayPlanReceiptStateEnum.fromJson(json[r'state'])!,
        loadKnown: mapValueOfType<bool>(json, r'loadKnown')!,
        addr: mapValueOfType<String>(json, r'addr'),
        planDigest: mapValueOfType<String>(json, r'planDigest'),
        detail: mapValueOfType<String>(json, r'detail'),
        evidence: SharingS3GatewayEvidence.fromJson(json[r'evidence']),
      );
    }
    return null;
  }

  static List<SharingS3GatewayPlanReceipt> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingS3GatewayPlanReceipt>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingS3GatewayPlanReceipt.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SharingS3GatewayPlanReceipt> mapFromJson(dynamic json) {
    final map = <String, SharingS3GatewayPlanReceipt>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SharingS3GatewayPlanReceipt.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SharingS3GatewayPlanReceipt-objects as value to a dart map
  static Map<String, List<SharingS3GatewayPlanReceipt>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SharingS3GatewayPlanReceipt>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SharingS3GatewayPlanReceipt.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'state',
    'loadKnown',
  };
}


enum SharingS3GatewayPlanReceiptStateEnum {
  serving._(r'serving'),
  provablyDead._(r'provably-dead'),
  unknown._(r'unknown'),
  ;

  /// Instantiate a new enum with the provided value.
  const SharingS3GatewayPlanReceiptStateEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [SharingS3GatewayPlanReceiptStateEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static SharingS3GatewayPlanReceiptStateEnum? fromJson(dynamic value) => SharingS3GatewayPlanReceiptStateEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [SharingS3GatewayPlanReceiptStateEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<SharingS3GatewayPlanReceiptStateEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingS3GatewayPlanReceiptStateEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingS3GatewayPlanReceiptStateEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [SharingS3GatewayPlanReceiptStateEnum] to String,
/// and [decode] dynamic data back to [SharingS3GatewayPlanReceiptStateEnum].
class SharingS3GatewayPlanReceiptStateEnumTypeTransformer {
  factory SharingS3GatewayPlanReceiptStateEnumTypeTransformer() => _instance ??= const SharingS3GatewayPlanReceiptStateEnumTypeTransformer._();

  const SharingS3GatewayPlanReceiptStateEnumTypeTransformer._();

  String encode(SharingS3GatewayPlanReceiptStateEnum data) => data._value;

  /// Returns the instance of [SharingS3GatewayPlanReceiptStateEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  SharingS3GatewayPlanReceiptStateEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is SharingS3GatewayPlanReceiptStateEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'serving': return SharingS3GatewayPlanReceiptStateEnum.serving;
        case r'provably-dead': return SharingS3GatewayPlanReceiptStateEnum.provablyDead;
        case r'unknown': return SharingS3GatewayPlanReceiptStateEnum.unknown;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static SharingS3GatewayPlanReceiptStateEnumTypeTransformer? _instance;
}
