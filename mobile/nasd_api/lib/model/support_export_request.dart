//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SupportExportRequest {
  /// Returns a new [SupportExportRequest] instance.
  SupportExportRequest({
    required this.level,
  });

  SupportExportRequestLevelEnum level;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SupportExportRequest &&
    other.level == level;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (level.hashCode);

  @override
  String toString() => 'SupportExportRequest[level=$level]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'level'] = this.level;
    return json;
  }

  /// Returns a new [SupportExportRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SupportExportRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'level'), 'Required key "SupportExportRequest[level]" is missing from JSON.');
        assert(json[r'level'] != null, 'Required key "SupportExportRequest[level]" has a null value in JSON.');
        return true;
      }());

      return SupportExportRequest(
        level: SupportExportRequestLevelEnum.fromJson(json[r'level'])!,
      );
    }
    return null;
  }

  static List<SupportExportRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SupportExportRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SupportExportRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SupportExportRequest> mapFromJson(dynamic json) {
    final map = <String, SupportExportRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SupportExportRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SupportExportRequest-objects as value to a dart map
  static Map<String, List<SupportExportRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SupportExportRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SupportExportRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'level',
  };
}


enum SupportExportRequestLevelEnum {
  basic._(r'basic'),
  admin._(r'admin'),
  ;

  /// Instantiate a new enum with the provided value.
  const SupportExportRequestLevelEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [SupportExportRequestLevelEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static SupportExportRequestLevelEnum? fromJson(dynamic value) => SupportExportRequestLevelEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [SupportExportRequestLevelEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<SupportExportRequestLevelEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SupportExportRequestLevelEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SupportExportRequestLevelEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [SupportExportRequestLevelEnum] to String,
/// and [decode] dynamic data back to [SupportExportRequestLevelEnum].
class SupportExportRequestLevelEnumTypeTransformer {
  factory SupportExportRequestLevelEnumTypeTransformer() => _instance ??= const SupportExportRequestLevelEnumTypeTransformer._();

  const SupportExportRequestLevelEnumTypeTransformer._();

  String encode(SupportExportRequestLevelEnum data) => data._value;

  /// Returns the instance of [SupportExportRequestLevelEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  SupportExportRequestLevelEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is SupportExportRequestLevelEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'basic': return SupportExportRequestLevelEnum.basic;
        case r'admin': return SupportExportRequestLevelEnum.admin;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static SupportExportRequestLevelEnumTypeTransformer? _instance;
}
