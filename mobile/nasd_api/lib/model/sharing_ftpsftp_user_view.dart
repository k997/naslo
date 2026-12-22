//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SharingFTPSFTPUserView {
  /// Returns a new [SharingFTPSFTPUserView] instance.
  SharingFTPSFTPUserView({
    required this.username,
    required this.status,
    required this.display,
    required this.mappable,
  });

  String username;

  /// 与 dump 源字节 status 同源(disabled = 显式 deny 的源字节区分)
  SharingFTPSFTPUserViewStatusEnum status;

  /// 四态 RW/RO/DENY/NONE;mappable=false 时为空串
  String display;

  bool mappable;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SharingFTPSFTPUserView &&
    other.username == username &&
    other.status == status &&
    other.display == display &&
    other.mappable == mappable;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (username.hashCode) +
    (status.hashCode) +
    (display.hashCode) +
    (mappable.hashCode);

  @override
  String toString() => 'SharingFTPSFTPUserView[username=$username, status=$status, display=$display, mappable=$mappable]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'username'] = this.username;
      json[r'status'] = this.status;
      json[r'display'] = this.display;
      json[r'mappable'] = this.mappable;
    return json;
  }

  /// Returns a new [SharingFTPSFTPUserView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SharingFTPSFTPUserView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'username'), 'Required key "SharingFTPSFTPUserView[username]" is missing from JSON.');
        assert(json[r'username'] != null, 'Required key "SharingFTPSFTPUserView[username]" has a null value in JSON.');
        assert(json.containsKey(r'status'), 'Required key "SharingFTPSFTPUserView[status]" is missing from JSON.');
        assert(json[r'status'] != null, 'Required key "SharingFTPSFTPUserView[status]" has a null value in JSON.');
        assert(json.containsKey(r'display'), 'Required key "SharingFTPSFTPUserView[display]" is missing from JSON.');
        assert(json[r'display'] != null, 'Required key "SharingFTPSFTPUserView[display]" has a null value in JSON.');
        assert(json.containsKey(r'mappable'), 'Required key "SharingFTPSFTPUserView[mappable]" is missing from JSON.');
        assert(json[r'mappable'] != null, 'Required key "SharingFTPSFTPUserView[mappable]" has a null value in JSON.');
        return true;
      }());

      return SharingFTPSFTPUserView(
        username: mapValueOfType<String>(json, r'username')!,
        status: SharingFTPSFTPUserViewStatusEnum.fromJson(json[r'status'])!,
        display: mapValueOfType<String>(json, r'display')!,
        mappable: mapValueOfType<bool>(json, r'mappable')!,
      );
    }
    return null;
  }

  static List<SharingFTPSFTPUserView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingFTPSFTPUserView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingFTPSFTPUserView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SharingFTPSFTPUserView> mapFromJson(dynamic json) {
    final map = <String, SharingFTPSFTPUserView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SharingFTPSFTPUserView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SharingFTPSFTPUserView-objects as value to a dart map
  static Map<String, List<SharingFTPSFTPUserView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SharingFTPSFTPUserView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SharingFTPSFTPUserView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'username',
    'status',
    'display',
    'mappable',
  };
}

/// 与 dump 源字节 status 同源(disabled = 显式 deny 的源字节区分)
enum SharingFTPSFTPUserViewStatusEnum {
  enabled._(r'enabled'),
  disabled._(r'disabled'),
  ;

  /// Instantiate a new enum with the provided value.
  const SharingFTPSFTPUserViewStatusEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [SharingFTPSFTPUserViewStatusEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static SharingFTPSFTPUserViewStatusEnum? fromJson(dynamic value) => SharingFTPSFTPUserViewStatusEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [SharingFTPSFTPUserViewStatusEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<SharingFTPSFTPUserViewStatusEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingFTPSFTPUserViewStatusEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingFTPSFTPUserViewStatusEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [SharingFTPSFTPUserViewStatusEnum] to String,
/// and [decode] dynamic data back to [SharingFTPSFTPUserViewStatusEnum].
class SharingFTPSFTPUserViewStatusEnumTypeTransformer {
  factory SharingFTPSFTPUserViewStatusEnumTypeTransformer() => _instance ??= const SharingFTPSFTPUserViewStatusEnumTypeTransformer._();

  const SharingFTPSFTPUserViewStatusEnumTypeTransformer._();

  String encode(SharingFTPSFTPUserViewStatusEnum data) => data._value;

  /// Returns the instance of [SharingFTPSFTPUserViewStatusEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  SharingFTPSFTPUserViewStatusEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is SharingFTPSFTPUserViewStatusEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'enabled': return SharingFTPSFTPUserViewStatusEnum.enabled;
        case r'disabled': return SharingFTPSFTPUserViewStatusEnum.disabled;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static SharingFTPSFTPUserViewStatusEnumTypeTransformer? _instance;
}
