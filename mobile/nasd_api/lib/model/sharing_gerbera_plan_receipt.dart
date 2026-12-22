//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SharingGerberaPlanReceipt {
  /// Returns a new [SharingGerberaPlanReceipt] instance.
  SharingGerberaPlanReceipt({
    required this.state,
    this.planDigest,
    this.configDigest,
    required this.restartPending,
    this.detail,
    this.observation,
  });

  SharingGerberaPlanReceiptStateEnum state;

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
  String? configDigest;

  /// 恒 true:运行中容器在重建(deploy)之前继续服务旧代际
  bool restartPending;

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
  SharingGerberaObservation? observation;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SharingGerberaPlanReceipt &&
    other.state == state &&
    other.planDigest == planDigest &&
    other.configDigest == configDigest &&
    other.restartPending == restartPending &&
    other.detail == detail &&
    other.observation == observation;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (state.hashCode) +
    (planDigest == null ? 0 : planDigest!.hashCode) +
    (configDigest == null ? 0 : configDigest!.hashCode) +
    (restartPending.hashCode) +
    (detail == null ? 0 : detail!.hashCode) +
    (observation == null ? 0 : observation!.hashCode);

  @override
  String toString() => 'SharingGerberaPlanReceipt[state=$state, planDigest=$planDigest, configDigest=$configDigest, restartPending=$restartPending, detail=$detail, observation=$observation]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'state'] = this.state;
    if (this.planDigest != null) {
      json[r'planDigest'] = this.planDigest;
    } else {
      json[r'planDigest'] = null;
    }
    if (this.configDigest != null) {
      json[r'configDigest'] = this.configDigest;
    } else {
      json[r'configDigest'] = null;
    }
      json[r'restartPending'] = this.restartPending;
    if (this.detail != null) {
      json[r'detail'] = this.detail;
    } else {
      json[r'detail'] = null;
    }
    if (this.observation != null) {
      json[r'observation'] = this.observation;
    } else {
      json[r'observation'] = null;
    }
    return json;
  }

  /// Returns a new [SharingGerberaPlanReceipt] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SharingGerberaPlanReceipt? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'state'), 'Required key "SharingGerberaPlanReceipt[state]" is missing from JSON.');
        assert(json[r'state'] != null, 'Required key "SharingGerberaPlanReceipt[state]" has a null value in JSON.');
        assert(json.containsKey(r'restartPending'), 'Required key "SharingGerberaPlanReceipt[restartPending]" is missing from JSON.');
        assert(json[r'restartPending'] != null, 'Required key "SharingGerberaPlanReceipt[restartPending]" has a null value in JSON.');
        return true;
      }());

      return SharingGerberaPlanReceipt(
        state: SharingGerberaPlanReceiptStateEnum.fromJson(json[r'state'])!,
        planDigest: mapValueOfType<String>(json, r'planDigest'),
        configDigest: mapValueOfType<String>(json, r'configDigest'),
        restartPending: mapValueOfType<bool>(json, r'restartPending')!,
        detail: mapValueOfType<String>(json, r'detail'),
        observation: SharingGerberaObservation.fromJson(json[r'observation']),
      );
    }
    return null;
  }

  static List<SharingGerberaPlanReceipt> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingGerberaPlanReceipt>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingGerberaPlanReceipt.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SharingGerberaPlanReceipt> mapFromJson(dynamic json) {
    final map = <String, SharingGerberaPlanReceipt>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SharingGerberaPlanReceipt.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SharingGerberaPlanReceipt-objects as value to a dart map
  static Map<String, List<SharingGerberaPlanReceipt>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SharingGerberaPlanReceipt>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SharingGerberaPlanReceipt.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'state',
    'restartPending',
  };
}


enum SharingGerberaPlanReceiptStateEnum {
  applied._(r'applied'),
  unknown._(r'unknown'),
  ;

  /// Instantiate a new enum with the provided value.
  const SharingGerberaPlanReceiptStateEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [SharingGerberaPlanReceiptStateEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static SharingGerberaPlanReceiptStateEnum? fromJson(dynamic value) => SharingGerberaPlanReceiptStateEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [SharingGerberaPlanReceiptStateEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<SharingGerberaPlanReceiptStateEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingGerberaPlanReceiptStateEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingGerberaPlanReceiptStateEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [SharingGerberaPlanReceiptStateEnum] to String,
/// and [decode] dynamic data back to [SharingGerberaPlanReceiptStateEnum].
class SharingGerberaPlanReceiptStateEnumTypeTransformer {
  factory SharingGerberaPlanReceiptStateEnumTypeTransformer() => _instance ??= const SharingGerberaPlanReceiptStateEnumTypeTransformer._();

  const SharingGerberaPlanReceiptStateEnumTypeTransformer._();

  String encode(SharingGerberaPlanReceiptStateEnum data) => data._value;

  /// Returns the instance of [SharingGerberaPlanReceiptStateEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  SharingGerberaPlanReceiptStateEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is SharingGerberaPlanReceiptStateEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'applied': return SharingGerberaPlanReceiptStateEnum.applied;
        case r'unknown': return SharingGerberaPlanReceiptStateEnum.unknown;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static SharingGerberaPlanReceiptStateEnumTypeTransformer? _instance;
}
