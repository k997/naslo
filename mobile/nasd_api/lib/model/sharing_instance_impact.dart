//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SharingInstanceImpact {
  /// Returns a new [SharingInstanceImpact] instance.
  SharingInstanceImpact({
    required this.instanceUid,
    required this.provider,
    required this.action,
    this.affected = const [],
    this.reason,
  });

  /// 登记面铸造的实例 ID(pin-*)
  String instanceUid;

  /// Provider 类别词(smb/ftpsftp/s3gateway)
  String provider;

  SharingInstanceImpactActionEnum action;

  /// 受影响资源清单(申报方如实列全,确认框直接上屏)
  List<String> affected;

  /// 为什么这是实例级动作的一句话(申报方省略则缺席)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? reason;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SharingInstanceImpact &&
    other.instanceUid == instanceUid &&
    other.provider == provider &&
    other.action == action &&
    _deepEquality.equals(other.affected, affected) &&
    other.reason == reason;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (instanceUid.hashCode) +
    (provider.hashCode) +
    (action.hashCode) +
    (affected.hashCode) +
    (reason == null ? 0 : reason!.hashCode);

  @override
  String toString() => 'SharingInstanceImpact[instanceUid=$instanceUid, provider=$provider, action=$action, affected=$affected, reason=$reason]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'instanceUid'] = this.instanceUid;
      json[r'provider'] = this.provider;
      json[r'action'] = this.action;
      json[r'affected'] = this.affected;
    if (this.reason != null) {
      json[r'reason'] = this.reason;
    } else {
      json[r'reason'] = null;
    }
    return json;
  }

  /// Returns a new [SharingInstanceImpact] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SharingInstanceImpact? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'instanceUid'), 'Required key "SharingInstanceImpact[instanceUid]" is missing from JSON.');
        assert(json[r'instanceUid'] != null, 'Required key "SharingInstanceImpact[instanceUid]" has a null value in JSON.');
        assert(json.containsKey(r'provider'), 'Required key "SharingInstanceImpact[provider]" is missing from JSON.');
        assert(json[r'provider'] != null, 'Required key "SharingInstanceImpact[provider]" has a null value in JSON.');
        assert(json.containsKey(r'action'), 'Required key "SharingInstanceImpact[action]" is missing from JSON.');
        assert(json[r'action'] != null, 'Required key "SharingInstanceImpact[action]" has a null value in JSON.');
        assert(json.containsKey(r'affected'), 'Required key "SharingInstanceImpact[affected]" is missing from JSON.');
        assert(json[r'affected'] != null, 'Required key "SharingInstanceImpact[affected]" has a null value in JSON.');
        return true;
      }());

      return SharingInstanceImpact(
        instanceUid: mapValueOfType<String>(json, r'instanceUid')!,
        provider: mapValueOfType<String>(json, r'provider')!,
        action: SharingInstanceImpactActionEnum.fromJson(json[r'action'])!,
        affected: json[r'affected'] is Iterable
            ? (json[r'affected'] as Iterable).cast<String>().toList(growable: false)
            : const [],
        reason: mapValueOfType<String>(json, r'reason'),
      );
    }
    return null;
  }

  static List<SharingInstanceImpact> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingInstanceImpact>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingInstanceImpact.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SharingInstanceImpact> mapFromJson(dynamic json) {
    final map = <String, SharingInstanceImpact>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SharingInstanceImpact.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SharingInstanceImpact-objects as value to a dart map
  static Map<String, List<SharingInstanceImpact>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SharingInstanceImpact>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SharingInstanceImpact.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'instanceUid',
    'provider',
    'action',
    'affected',
  };
}


enum SharingInstanceImpactActionEnum {
  configPeriodApply._(r'config.apply'),
  usersPeriodWrite._(r'users.write'),
  processPeriodStart._(r'process.start'),
  processPeriodStop._(r'process.stop'),
  ;

  /// Instantiate a new enum with the provided value.
  const SharingInstanceImpactActionEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [SharingInstanceImpactActionEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static SharingInstanceImpactActionEnum? fromJson(dynamic value) => SharingInstanceImpactActionEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [SharingInstanceImpactActionEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<SharingInstanceImpactActionEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingInstanceImpactActionEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingInstanceImpactActionEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [SharingInstanceImpactActionEnum] to String,
/// and [decode] dynamic data back to [SharingInstanceImpactActionEnum].
class SharingInstanceImpactActionEnumTypeTransformer {
  factory SharingInstanceImpactActionEnumTypeTransformer() => _instance ??= const SharingInstanceImpactActionEnumTypeTransformer._();

  const SharingInstanceImpactActionEnumTypeTransformer._();

  String encode(SharingInstanceImpactActionEnum data) => data._value;

  /// Returns the instance of [SharingInstanceImpactActionEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  SharingInstanceImpactActionEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is SharingInstanceImpactActionEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'config.apply': return SharingInstanceImpactActionEnum.configPeriodApply;
        case r'users.write': return SharingInstanceImpactActionEnum.usersPeriodWrite;
        case r'process.start': return SharingInstanceImpactActionEnum.processPeriodStart;
        case r'process.stop': return SharingInstanceImpactActionEnum.processPeriodStop;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static SharingInstanceImpactActionEnumTypeTransformer? _instance;
}
