//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SharingGerberaFace {
  /// Returns a new [SharingGerberaFace] instance.
  SharingGerberaFace({
    required this.outcome,
    this.detail,
    this.observedFriendlyName,
    this.observedUDN,
  });

  /// Unknown = 探测通道没产结果(不可观察 ≠ 不在服务)
  SharingGerberaFaceOutcomeEnum outcome;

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
  String? observedFriendlyName;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? observedUDN;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SharingGerberaFace &&
    other.outcome == outcome &&
    other.detail == detail &&
    other.observedFriendlyName == observedFriendlyName &&
    other.observedUDN == observedUDN;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (outcome.hashCode) +
    (detail == null ? 0 : detail!.hashCode) +
    (observedFriendlyName == null ? 0 : observedFriendlyName!.hashCode) +
    (observedUDN == null ? 0 : observedUDN!.hashCode);

  @override
  String toString() => 'SharingGerberaFace[outcome=$outcome, detail=$detail, observedFriendlyName=$observedFriendlyName, observedUDN=$observedUDN]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'outcome'] = this.outcome;
    if (this.detail != null) {
      json[r'detail'] = this.detail;
    } else {
      json[r'detail'] = null;
    }
    if (this.observedFriendlyName != null) {
      json[r'observedFriendlyName'] = this.observedFriendlyName;
    } else {
      json[r'observedFriendlyName'] = null;
    }
    if (this.observedUDN != null) {
      json[r'observedUDN'] = this.observedUDN;
    } else {
      json[r'observedUDN'] = null;
    }
    return json;
  }

  /// Returns a new [SharingGerberaFace] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SharingGerberaFace? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'outcome'), 'Required key "SharingGerberaFace[outcome]" is missing from JSON.');
        assert(json[r'outcome'] != null, 'Required key "SharingGerberaFace[outcome]" has a null value in JSON.');
        return true;
      }());

      return SharingGerberaFace(
        outcome: SharingGerberaFaceOutcomeEnum.fromJson(json[r'outcome'])!,
        detail: mapValueOfType<String>(json, r'detail'),
        observedFriendlyName: mapValueOfType<String>(json, r'observedFriendlyName'),
        observedUDN: mapValueOfType<String>(json, r'observedUDN'),
      );
    }
    return null;
  }

  static List<SharingGerberaFace> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingGerberaFace>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingGerberaFace.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SharingGerberaFace> mapFromJson(dynamic json) {
    final map = <String, SharingGerberaFace>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SharingGerberaFace.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SharingGerberaFace-objects as value to a dart map
  static Map<String, List<SharingGerberaFace>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SharingGerberaFace>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SharingGerberaFace.listFromJson(entry.value, growable: growable,);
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
enum SharingGerberaFaceOutcomeEnum {
  served._(r'Served'),
  notServed._(r'NotServed'),
  unknown._(r'Unknown'),
  ;

  /// Instantiate a new enum with the provided value.
  const SharingGerberaFaceOutcomeEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [SharingGerberaFaceOutcomeEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static SharingGerberaFaceOutcomeEnum? fromJson(dynamic value) => SharingGerberaFaceOutcomeEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [SharingGerberaFaceOutcomeEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<SharingGerberaFaceOutcomeEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingGerberaFaceOutcomeEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingGerberaFaceOutcomeEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [SharingGerberaFaceOutcomeEnum] to String,
/// and [decode] dynamic data back to [SharingGerberaFaceOutcomeEnum].
class SharingGerberaFaceOutcomeEnumTypeTransformer {
  factory SharingGerberaFaceOutcomeEnumTypeTransformer() => _instance ??= const SharingGerberaFaceOutcomeEnumTypeTransformer._();

  const SharingGerberaFaceOutcomeEnumTypeTransformer._();

  String encode(SharingGerberaFaceOutcomeEnum data) => data._value;

  /// Returns the instance of [SharingGerberaFaceOutcomeEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  SharingGerberaFaceOutcomeEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is SharingGerberaFaceOutcomeEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'Served': return SharingGerberaFaceOutcomeEnum.served;
        case r'NotServed': return SharingGerberaFaceOutcomeEnum.notServed;
        case r'Unknown': return SharingGerberaFaceOutcomeEnum.unknown;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static SharingGerberaFaceOutcomeEnumTypeTransformer? _instance;
}
