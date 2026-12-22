//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SharingFTPSFTPObservationViewUsers {
  /// Returns a new [SharingFTPSFTPObservationViewUsers] instance.
  SharingFTPSFTPObservationViewUsers({
    required this.outcome,
    this.detail,
  });

  SharingFTPSFTPObservationViewUsersOutcomeEnum outcome;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? detail;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SharingFTPSFTPObservationViewUsers &&
    other.outcome == outcome &&
    other.detail == detail;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (outcome.hashCode) +
    (detail == null ? 0 : detail!.hashCode);

  @override
  String toString() => 'SharingFTPSFTPObservationViewUsers[outcome=$outcome, detail=$detail]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'outcome'] = this.outcome;
    if (this.detail != null) {
      json[r'detail'] = this.detail;
    } else {
      json[r'detail'] = null;
    }
    return json;
  }

  /// Returns a new [SharingFTPSFTPObservationViewUsers] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SharingFTPSFTPObservationViewUsers? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'outcome'), 'Required key "SharingFTPSFTPObservationViewUsers[outcome]" is missing from JSON.');
        assert(json[r'outcome'] != null, 'Required key "SharingFTPSFTPObservationViewUsers[outcome]" has a null value in JSON.');
        return true;
      }());

      return SharingFTPSFTPObservationViewUsers(
        outcome: SharingFTPSFTPObservationViewUsersOutcomeEnum.fromJson(json[r'outcome'])!,
        detail: mapValueOfType<String>(json, r'detail'),
      );
    }
    return null;
  }

  static List<SharingFTPSFTPObservationViewUsers> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingFTPSFTPObservationViewUsers>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingFTPSFTPObservationViewUsers.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SharingFTPSFTPObservationViewUsers> mapFromJson(dynamic json) {
    final map = <String, SharingFTPSFTPObservationViewUsers>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SharingFTPSFTPObservationViewUsers.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SharingFTPSFTPObservationViewUsers-objects as value to a dart map
  static Map<String, List<SharingFTPSFTPObservationViewUsers>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SharingFTPSFTPObservationViewUsers>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SharingFTPSFTPObservationViewUsers.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'outcome',
  };
}


enum SharingFTPSFTPObservationViewUsersOutcomeEnum {
  valid._(r'Valid'),
  invalid._(r'Invalid'),
  unknown._(r'Unknown'),
  ;

  /// Instantiate a new enum with the provided value.
  const SharingFTPSFTPObservationViewUsersOutcomeEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [SharingFTPSFTPObservationViewUsersOutcomeEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static SharingFTPSFTPObservationViewUsersOutcomeEnum? fromJson(dynamic value) => SharingFTPSFTPObservationViewUsersOutcomeEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [SharingFTPSFTPObservationViewUsersOutcomeEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<SharingFTPSFTPObservationViewUsersOutcomeEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingFTPSFTPObservationViewUsersOutcomeEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingFTPSFTPObservationViewUsersOutcomeEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [SharingFTPSFTPObservationViewUsersOutcomeEnum] to String,
/// and [decode] dynamic data back to [SharingFTPSFTPObservationViewUsersOutcomeEnum].
class SharingFTPSFTPObservationViewUsersOutcomeEnumTypeTransformer {
  factory SharingFTPSFTPObservationViewUsersOutcomeEnumTypeTransformer() => _instance ??= const SharingFTPSFTPObservationViewUsersOutcomeEnumTypeTransformer._();

  const SharingFTPSFTPObservationViewUsersOutcomeEnumTypeTransformer._();

  String encode(SharingFTPSFTPObservationViewUsersOutcomeEnum data) => data._value;

  /// Returns the instance of [SharingFTPSFTPObservationViewUsersOutcomeEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  SharingFTPSFTPObservationViewUsersOutcomeEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is SharingFTPSFTPObservationViewUsersOutcomeEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'Valid': return SharingFTPSFTPObservationViewUsersOutcomeEnum.valid;
        case r'Invalid': return SharingFTPSFTPObservationViewUsersOutcomeEnum.invalid;
        case r'Unknown': return SharingFTPSFTPObservationViewUsersOutcomeEnum.unknown;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static SharingFTPSFTPObservationViewUsersOutcomeEnumTypeTransformer? _instance;
}
