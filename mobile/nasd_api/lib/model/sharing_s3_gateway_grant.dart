//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SharingS3GatewayGrant {
  /// Returns a new [SharingS3GatewayGrant] instance.
  SharingS3GatewayGrant({
    required this.account,
    this.actions = const [],
  });

  /// access key ID(大写字母数字)
  String account;

  /// 实机验证过的 S3 动作词汇(v1.8.0 真容器正/负腿逐词钉死)
  List<SharingS3GatewayGrantActionsEnum> actions;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SharingS3GatewayGrant &&
    other.account == account &&
    _deepEquality.equals(other.actions, actions);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (account.hashCode) +
    (actions.hashCode);

  @override
  String toString() => 'SharingS3GatewayGrant[account=$account, actions=$actions]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'account'] = this.account;
      json[r'actions'] = this.actions;
    return json;
  }

  /// Returns a new [SharingS3GatewayGrant] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SharingS3GatewayGrant? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'account'), 'Required key "SharingS3GatewayGrant[account]" is missing from JSON.');
        assert(json[r'account'] != null, 'Required key "SharingS3GatewayGrant[account]" has a null value in JSON.');
        assert(json.containsKey(r'actions'), 'Required key "SharingS3GatewayGrant[actions]" is missing from JSON.');
        assert(json[r'actions'] != null, 'Required key "SharingS3GatewayGrant[actions]" has a null value in JSON.');
        return true;
      }());

      return SharingS3GatewayGrant(
        account: mapValueOfType<String>(json, r'account')!,
        actions: SharingS3GatewayGrantActionsEnum.listFromJson(json[r'actions']),
      );
    }
    return null;
  }

  static List<SharingS3GatewayGrant> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingS3GatewayGrant>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingS3GatewayGrant.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SharingS3GatewayGrant> mapFromJson(dynamic json) {
    final map = <String, SharingS3GatewayGrant>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SharingS3GatewayGrant.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SharingS3GatewayGrant-objects as value to a dart map
  static Map<String, List<SharingS3GatewayGrant>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SharingS3GatewayGrant>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SharingS3GatewayGrant.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'account',
    'actions',
  };
}


enum SharingS3GatewayGrantActionsEnum {
  s3ColonGetObject._(r's3:GetObject'),
  s3ColonPutObject._(r's3:PutObject'),
  s3ColonDeleteObject._(r's3:DeleteObject'),
  s3ColonListBucket._(r's3:ListBucket'),
  ;

  /// Instantiate a new enum with the provided value.
  const SharingS3GatewayGrantActionsEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [SharingS3GatewayGrantActionsEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static SharingS3GatewayGrantActionsEnum? fromJson(dynamic value) => SharingS3GatewayGrantActionsEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [SharingS3GatewayGrantActionsEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<SharingS3GatewayGrantActionsEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingS3GatewayGrantActionsEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingS3GatewayGrantActionsEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [SharingS3GatewayGrantActionsEnum] to String,
/// and [decode] dynamic data back to [SharingS3GatewayGrantActionsEnum].
class SharingS3GatewayGrantActionsEnumTypeTransformer {
  factory SharingS3GatewayGrantActionsEnumTypeTransformer() => _instance ??= const SharingS3GatewayGrantActionsEnumTypeTransformer._();

  const SharingS3GatewayGrantActionsEnumTypeTransformer._();

  String encode(SharingS3GatewayGrantActionsEnum data) => data._value;

  /// Returns the instance of [SharingS3GatewayGrantActionsEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  SharingS3GatewayGrantActionsEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is SharingS3GatewayGrantActionsEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r's3:GetObject': return SharingS3GatewayGrantActionsEnum.s3ColonGetObject;
        case r's3:PutObject': return SharingS3GatewayGrantActionsEnum.s3ColonPutObject;
        case r's3:DeleteObject': return SharingS3GatewayGrantActionsEnum.s3ColonDeleteObject;
        case r's3:ListBucket': return SharingS3GatewayGrantActionsEnum.s3ColonListBucket;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static SharingS3GatewayGrantActionsEnumTypeTransformer? _instance;
}
