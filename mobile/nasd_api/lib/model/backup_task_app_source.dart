//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class BackupTaskAppSource {
  /// Returns a new [BackupTaskAppSource] instance.
  BackupTaskAppSource({
    required this.kind,
    required this.appUid,
  });

  BackupTaskAppSourceKindEnum kind;

  String appUid;

  @override
  bool operator ==(Object other) => identical(this, other) || other is BackupTaskAppSource &&
    other.kind == kind &&
    other.appUid == appUid;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (kind.hashCode) +
    (appUid.hashCode);

  @override
  String toString() => 'BackupTaskAppSource[kind=$kind, appUid=$appUid]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'kind'] = this.kind;
      json[r'appUid'] = this.appUid;
    return json;
  }

  /// Returns a new [BackupTaskAppSource] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static BackupTaskAppSource? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'kind'), 'Required key "BackupTaskAppSource[kind]" is missing from JSON.');
        assert(json[r'kind'] != null, 'Required key "BackupTaskAppSource[kind]" has a null value in JSON.');
        assert(json.containsKey(r'appUid'), 'Required key "BackupTaskAppSource[appUid]" is missing from JSON.');
        assert(json[r'appUid'] != null, 'Required key "BackupTaskAppSource[appUid]" has a null value in JSON.');
        return true;
      }());

      return BackupTaskAppSource(
        kind: BackupTaskAppSourceKindEnum.fromJson(json[r'kind'])!,
        appUid: mapValueOfType<String>(json, r'appUid')!,
      );
    }
    return null;
  }

  static List<BackupTaskAppSource> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <BackupTaskAppSource>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = BackupTaskAppSource.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, BackupTaskAppSource> mapFromJson(dynamic json) {
    final map = <String, BackupTaskAppSource>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = BackupTaskAppSource.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of BackupTaskAppSource-objects as value to a dart map
  static Map<String, List<BackupTaskAppSource>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<BackupTaskAppSource>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = BackupTaskAppSource.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'kind',
    'appUid',
  };
}


enum BackupTaskAppSourceKindEnum {
  jellyfin._(r'jellyfin'),
  immich._(r'immich'),
  ;

  /// Instantiate a new enum with the provided value.
  const BackupTaskAppSourceKindEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [BackupTaskAppSourceKindEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static BackupTaskAppSourceKindEnum? fromJson(dynamic value) => BackupTaskAppSourceKindEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [BackupTaskAppSourceKindEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<BackupTaskAppSourceKindEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <BackupTaskAppSourceKindEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = BackupTaskAppSourceKindEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [BackupTaskAppSourceKindEnum] to String,
/// and [decode] dynamic data back to [BackupTaskAppSourceKindEnum].
class BackupTaskAppSourceKindEnumTypeTransformer {
  factory BackupTaskAppSourceKindEnumTypeTransformer() => _instance ??= const BackupTaskAppSourceKindEnumTypeTransformer._();

  const BackupTaskAppSourceKindEnumTypeTransformer._();

  String encode(BackupTaskAppSourceKindEnum data) => data._value;

  /// Returns the instance of [BackupTaskAppSourceKindEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  BackupTaskAppSourceKindEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is BackupTaskAppSourceKindEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'jellyfin': return BackupTaskAppSourceKindEnum.jellyfin;
        case r'immich': return BackupTaskAppSourceKindEnum.immich;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static BackupTaskAppSourceKindEnumTypeTransformer? _instance;
}
