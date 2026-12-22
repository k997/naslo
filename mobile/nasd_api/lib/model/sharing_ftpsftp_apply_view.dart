//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SharingFTPSFTPApplyView {
  /// Returns a new [SharingFTPSFTPApplyView] instance.
  SharingFTPSFTPApplyView({
    required this.state,
    required this.configDigest,
    required this.usersDigest,
    required this.restartPending,
    this.detail,
  });

  SharingFTPSFTPApplyViewStateEnum state;

  String configDigest;

  String usersDigest;

  bool restartPending;

  /// 结局的人读细节(省略 = 无)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? detail;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SharingFTPSFTPApplyView &&
    other.state == state &&
    other.configDigest == configDigest &&
    other.usersDigest == usersDigest &&
    other.restartPending == restartPending &&
    other.detail == detail;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (state.hashCode) +
    (configDigest.hashCode) +
    (usersDigest.hashCode) +
    (restartPending.hashCode) +
    (detail == null ? 0 : detail!.hashCode);

  @override
  String toString() => 'SharingFTPSFTPApplyView[state=$state, configDigest=$configDigest, usersDigest=$usersDigest, restartPending=$restartPending, detail=$detail]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'state'] = this.state;
      json[r'configDigest'] = this.configDigest;
      json[r'usersDigest'] = this.usersDigest;
      json[r'restartPending'] = this.restartPending;
    if (this.detail != null) {
      json[r'detail'] = this.detail;
    } else {
      json[r'detail'] = null;
    }
    return json;
  }

  /// Returns a new [SharingFTPSFTPApplyView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SharingFTPSFTPApplyView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'state'), 'Required key "SharingFTPSFTPApplyView[state]" is missing from JSON.');
        assert(json[r'state'] != null, 'Required key "SharingFTPSFTPApplyView[state]" has a null value in JSON.');
        assert(json.containsKey(r'configDigest'), 'Required key "SharingFTPSFTPApplyView[configDigest]" is missing from JSON.');
        assert(json[r'configDigest'] != null, 'Required key "SharingFTPSFTPApplyView[configDigest]" has a null value in JSON.');
        assert(json.containsKey(r'usersDigest'), 'Required key "SharingFTPSFTPApplyView[usersDigest]" is missing from JSON.');
        assert(json[r'usersDigest'] != null, 'Required key "SharingFTPSFTPApplyView[usersDigest]" has a null value in JSON.');
        assert(json.containsKey(r'restartPending'), 'Required key "SharingFTPSFTPApplyView[restartPending]" is missing from JSON.');
        assert(json[r'restartPending'] != null, 'Required key "SharingFTPSFTPApplyView[restartPending]" has a null value in JSON.');
        return true;
      }());

      return SharingFTPSFTPApplyView(
        state: SharingFTPSFTPApplyViewStateEnum.fromJson(json[r'state'])!,
        configDigest: mapValueOfType<String>(json, r'configDigest')!,
        usersDigest: mapValueOfType<String>(json, r'usersDigest')!,
        restartPending: mapValueOfType<bool>(json, r'restartPending')!,
        detail: mapValueOfType<String>(json, r'detail'),
      );
    }
    return null;
  }

  static List<SharingFTPSFTPApplyView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingFTPSFTPApplyView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingFTPSFTPApplyView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SharingFTPSFTPApplyView> mapFromJson(dynamic json) {
    final map = <String, SharingFTPSFTPApplyView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SharingFTPSFTPApplyView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SharingFTPSFTPApplyView-objects as value to a dart map
  static Map<String, List<SharingFTPSFTPApplyView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SharingFTPSFTPApplyView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SharingFTPSFTPApplyView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'state',
    'configDigest',
    'usersDigest',
    'restartPending',
  };
}


enum SharingFTPSFTPApplyViewStateEnum {
  applied._(r'applied'),
  unknown._(r'unknown'),
  ;

  /// Instantiate a new enum with the provided value.
  const SharingFTPSFTPApplyViewStateEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [SharingFTPSFTPApplyViewStateEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static SharingFTPSFTPApplyViewStateEnum? fromJson(dynamic value) => SharingFTPSFTPApplyViewStateEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [SharingFTPSFTPApplyViewStateEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<SharingFTPSFTPApplyViewStateEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingFTPSFTPApplyViewStateEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingFTPSFTPApplyViewStateEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [SharingFTPSFTPApplyViewStateEnum] to String,
/// and [decode] dynamic data back to [SharingFTPSFTPApplyViewStateEnum].
class SharingFTPSFTPApplyViewStateEnumTypeTransformer {
  factory SharingFTPSFTPApplyViewStateEnumTypeTransformer() => _instance ??= const SharingFTPSFTPApplyViewStateEnumTypeTransformer._();

  const SharingFTPSFTPApplyViewStateEnumTypeTransformer._();

  String encode(SharingFTPSFTPApplyViewStateEnum data) => data._value;

  /// Returns the instance of [SharingFTPSFTPApplyViewStateEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  SharingFTPSFTPApplyViewStateEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is SharingFTPSFTPApplyViewStateEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'applied': return SharingFTPSFTPApplyViewStateEnum.applied;
        case r'unknown': return SharingFTPSFTPApplyViewStateEnum.unknown;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static SharingFTPSFTPApplyViewStateEnumTypeTransformer? _instance;
}
