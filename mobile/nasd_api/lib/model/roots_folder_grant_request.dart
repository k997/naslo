//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class RootsFolderGrantRequest {
  /// Returns a new [RootsFolderGrantRequest] instance.
  RootsFolderGrantRequest({
    required this.subject,
    required this.access,
  });

  /// 被授权主体(裸 UID 或 \"group:<组UID>\")
  String subject;

  /// 覆盖词汇(DENY 不在本词汇
  RootsFolderGrantRequestAccessEnum access;

  @override
  bool operator ==(Object other) => identical(this, other) || other is RootsFolderGrantRequest &&
    other.subject == subject &&
    other.access == access;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (subject.hashCode) +
    (access.hashCode);

  @override
  String toString() => 'RootsFolderGrantRequest[subject=$subject, access=$access]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'subject'] = this.subject;
      json[r'access'] = this.access;
    return json;
  }

  /// Returns a new [RootsFolderGrantRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static RootsFolderGrantRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'subject'), 'Required key "RootsFolderGrantRequest[subject]" is missing from JSON.');
        assert(json[r'subject'] != null, 'Required key "RootsFolderGrantRequest[subject]" has a null value in JSON.');
        assert(json.containsKey(r'access'), 'Required key "RootsFolderGrantRequest[access]" is missing from JSON.');
        assert(json[r'access'] != null, 'Required key "RootsFolderGrantRequest[access]" has a null value in JSON.');
        return true;
      }());

      return RootsFolderGrantRequest(
        subject: mapValueOfType<String>(json, r'subject')!,
        access: RootsFolderGrantRequestAccessEnum.fromJson(json[r'access'])!,
      );
    }
    return null;
  }

  static List<RootsFolderGrantRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <RootsFolderGrantRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = RootsFolderGrantRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, RootsFolderGrantRequest> mapFromJson(dynamic json) {
    final map = <String, RootsFolderGrantRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = RootsFolderGrantRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of RootsFolderGrantRequest-objects as value to a dart map
  static Map<String, List<RootsFolderGrantRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<RootsFolderGrantRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = RootsFolderGrantRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'subject',
    'access',
  };
}

/// 覆盖词汇(DENY 不在本词汇
enum RootsFolderGrantRequestAccessEnum {
  RW._(r'RW'),
  RO._(r'RO'),
  ;

  /// Instantiate a new enum with the provided value.
  const RootsFolderGrantRequestAccessEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [RootsFolderGrantRequestAccessEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static RootsFolderGrantRequestAccessEnum? fromJson(dynamic value) => RootsFolderGrantRequestAccessEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [RootsFolderGrantRequestAccessEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<RootsFolderGrantRequestAccessEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <RootsFolderGrantRequestAccessEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = RootsFolderGrantRequestAccessEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [RootsFolderGrantRequestAccessEnum] to String,
/// and [decode] dynamic data back to [RootsFolderGrantRequestAccessEnum].
class RootsFolderGrantRequestAccessEnumTypeTransformer {
  factory RootsFolderGrantRequestAccessEnumTypeTransformer() => _instance ??= const RootsFolderGrantRequestAccessEnumTypeTransformer._();

  const RootsFolderGrantRequestAccessEnumTypeTransformer._();

  String encode(RootsFolderGrantRequestAccessEnum data) => data._value;

  /// Returns the instance of [RootsFolderGrantRequestAccessEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  RootsFolderGrantRequestAccessEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is RootsFolderGrantRequestAccessEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'RW': return RootsFolderGrantRequestAccessEnum.RW;
        case r'RO': return RootsFolderGrantRequestAccessEnum.RO;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static RootsFolderGrantRequestAccessEnumTypeTransformer? _instance;
}
