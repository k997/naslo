//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SharingInstanceListView {
  /// Returns a new [SharingInstanceListView] instance.
  SharingInstanceListView({
    required this.instanceUid,
    required this.provider,
    required this.creation,
    required this.identityState,
    required this.creationMarker,
    required this.createdAt,
    required this.updatedAt,
  });

  /// 登记面铸造的实例 ID(pin-*)
  String instanceUid;

  /// Provider 类别词(smb/sftpgo/gerbera/s3gateway/nfs)
  String provider;

  /// 创建归属(§3.2;创建归属与 Managed 管理关系分开)
  SharingInstanceListViewCreationEnum creation;

  /// 身份连续性两态;Disputed 行如实带状态词出现(管理写入已被域闸暂停
  SharingInstanceListViewIdentityStateEnum identityState;

  /// NAS-created 实例的持久创建标识(External 恒空)
  String creationMarker;

  String createdAt;

  String updatedAt;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SharingInstanceListView &&
    other.instanceUid == instanceUid &&
    other.provider == provider &&
    other.creation == creation &&
    other.identityState == identityState &&
    other.creationMarker == creationMarker &&
    other.createdAt == createdAt &&
    other.updatedAt == updatedAt;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (instanceUid.hashCode) +
    (provider.hashCode) +
    (creation.hashCode) +
    (identityState.hashCode) +
    (creationMarker.hashCode) +
    (createdAt.hashCode) +
    (updatedAt.hashCode);

  @override
  String toString() => 'SharingInstanceListView[instanceUid=$instanceUid, provider=$provider, creation=$creation, identityState=$identityState, creationMarker=$creationMarker, createdAt=$createdAt, updatedAt=$updatedAt]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'instanceUid'] = this.instanceUid;
      json[r'provider'] = this.provider;
      json[r'creation'] = this.creation;
      json[r'identityState'] = this.identityState;
      json[r'creationMarker'] = this.creationMarker;
      json[r'createdAt'] = this.createdAt;
      json[r'updatedAt'] = this.updatedAt;
    return json;
  }

  /// Returns a new [SharingInstanceListView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SharingInstanceListView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'instanceUid'), 'Required key "SharingInstanceListView[instanceUid]" is missing from JSON.');
        assert(json[r'instanceUid'] != null, 'Required key "SharingInstanceListView[instanceUid]" has a null value in JSON.');
        assert(json.containsKey(r'provider'), 'Required key "SharingInstanceListView[provider]" is missing from JSON.');
        assert(json[r'provider'] != null, 'Required key "SharingInstanceListView[provider]" has a null value in JSON.');
        assert(json.containsKey(r'creation'), 'Required key "SharingInstanceListView[creation]" is missing from JSON.');
        assert(json[r'creation'] != null, 'Required key "SharingInstanceListView[creation]" has a null value in JSON.');
        assert(json.containsKey(r'identityState'), 'Required key "SharingInstanceListView[identityState]" is missing from JSON.');
        assert(json[r'identityState'] != null, 'Required key "SharingInstanceListView[identityState]" has a null value in JSON.');
        assert(json.containsKey(r'creationMarker'), 'Required key "SharingInstanceListView[creationMarker]" is missing from JSON.');
        assert(json[r'creationMarker'] != null, 'Required key "SharingInstanceListView[creationMarker]" has a null value in JSON.');
        assert(json.containsKey(r'createdAt'), 'Required key "SharingInstanceListView[createdAt]" is missing from JSON.');
        assert(json[r'createdAt'] != null, 'Required key "SharingInstanceListView[createdAt]" has a null value in JSON.');
        assert(json.containsKey(r'updatedAt'), 'Required key "SharingInstanceListView[updatedAt]" is missing from JSON.');
        assert(json[r'updatedAt'] != null, 'Required key "SharingInstanceListView[updatedAt]" has a null value in JSON.');
        return true;
      }());

      return SharingInstanceListView(
        instanceUid: mapValueOfType<String>(json, r'instanceUid')!,
        provider: mapValueOfType<String>(json, r'provider')!,
        creation: SharingInstanceListViewCreationEnum.fromJson(json[r'creation'])!,
        identityState: SharingInstanceListViewIdentityStateEnum.fromJson(json[r'identityState'])!,
        creationMarker: mapValueOfType<String>(json, r'creationMarker')!,
        createdAt: mapValueOfType<String>(json, r'createdAt')!,
        updatedAt: mapValueOfType<String>(json, r'updatedAt')!,
      );
    }
    return null;
  }

  static List<SharingInstanceListView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingInstanceListView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingInstanceListView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SharingInstanceListView> mapFromJson(dynamic json) {
    final map = <String, SharingInstanceListView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SharingInstanceListView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SharingInstanceListView-objects as value to a dart map
  static Map<String, List<SharingInstanceListView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SharingInstanceListView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SharingInstanceListView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'instanceUid',
    'provider',
    'creation',
    'identityState',
    'creationMarker',
    'createdAt',
    'updatedAt',
  };
}

/// 创建归属(§3.2;创建归属与 Managed 管理关系分开)
enum SharingInstanceListViewCreationEnum {
  nASCreated._(r'NASCreated'),
  external_._(r'External'),
  ;

  /// Instantiate a new enum with the provided value.
  const SharingInstanceListViewCreationEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [SharingInstanceListViewCreationEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static SharingInstanceListViewCreationEnum? fromJson(dynamic value) => SharingInstanceListViewCreationEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [SharingInstanceListViewCreationEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<SharingInstanceListViewCreationEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingInstanceListViewCreationEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingInstanceListViewCreationEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [SharingInstanceListViewCreationEnum] to String,
/// and [decode] dynamic data back to [SharingInstanceListViewCreationEnum].
class SharingInstanceListViewCreationEnumTypeTransformer {
  factory SharingInstanceListViewCreationEnumTypeTransformer() => _instance ??= const SharingInstanceListViewCreationEnumTypeTransformer._();

  const SharingInstanceListViewCreationEnumTypeTransformer._();

  String encode(SharingInstanceListViewCreationEnum data) => data._value;

  /// Returns the instance of [SharingInstanceListViewCreationEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  SharingInstanceListViewCreationEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is SharingInstanceListViewCreationEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'NASCreated': return SharingInstanceListViewCreationEnum.nASCreated;
        case r'External': return SharingInstanceListViewCreationEnum.external_;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static SharingInstanceListViewCreationEnumTypeTransformer? _instance;
}


/// 身份连续性两态;Disputed 行如实带状态词出现(管理写入已被域闸暂停
enum SharingInstanceListViewIdentityStateEnum {
  confirmed._(r'Confirmed'),
  disputed._(r'Disputed'),
  ;

  /// Instantiate a new enum with the provided value.
  const SharingInstanceListViewIdentityStateEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [SharingInstanceListViewIdentityStateEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static SharingInstanceListViewIdentityStateEnum? fromJson(dynamic value) => SharingInstanceListViewIdentityStateEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [SharingInstanceListViewIdentityStateEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<SharingInstanceListViewIdentityStateEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingInstanceListViewIdentityStateEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingInstanceListViewIdentityStateEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [SharingInstanceListViewIdentityStateEnum] to String,
/// and [decode] dynamic data back to [SharingInstanceListViewIdentityStateEnum].
class SharingInstanceListViewIdentityStateEnumTypeTransformer {
  factory SharingInstanceListViewIdentityStateEnumTypeTransformer() => _instance ??= const SharingInstanceListViewIdentityStateEnumTypeTransformer._();

  const SharingInstanceListViewIdentityStateEnumTypeTransformer._();

  String encode(SharingInstanceListViewIdentityStateEnum data) => data._value;

  /// Returns the instance of [SharingInstanceListViewIdentityStateEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  SharingInstanceListViewIdentityStateEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is SharingInstanceListViewIdentityStateEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'Confirmed': return SharingInstanceListViewIdentityStateEnum.confirmed;
        case r'Disputed': return SharingInstanceListViewIdentityStateEnum.disputed;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static SharingInstanceListViewIdentityStateEnumTypeTransformer? _instance;
}
