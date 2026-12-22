//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class NativeServiceImpact {
  /// Returns a new [NativeServiceImpact] instance.
  NativeServiceImpact({
    required this.instanceUid,
    required this.provider,
    required this.action,
    this.affected = const [],
    this.reason,
  });

  String instanceUid;

  NativeServiceImpactProviderEnum provider;

  NativeServiceImpactActionEnum action;

  /// 受影响资源清单(登记的宿主 unit 进程)
  List<String> affected;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? reason;

  @override
  bool operator ==(Object other) => identical(this, other) || other is NativeServiceImpact &&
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
  String toString() => 'NativeServiceImpact[instanceUid=$instanceUid, provider=$provider, action=$action, affected=$affected, reason=$reason]';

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

  /// Returns a new [NativeServiceImpact] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static NativeServiceImpact? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'instanceUid'), 'Required key "NativeServiceImpact[instanceUid]" is missing from JSON.');
        assert(json[r'instanceUid'] != null, 'Required key "NativeServiceImpact[instanceUid]" has a null value in JSON.');
        assert(json.containsKey(r'provider'), 'Required key "NativeServiceImpact[provider]" is missing from JSON.');
        assert(json[r'provider'] != null, 'Required key "NativeServiceImpact[provider]" has a null value in JSON.');
        assert(json.containsKey(r'action'), 'Required key "NativeServiceImpact[action]" is missing from JSON.');
        assert(json[r'action'] != null, 'Required key "NativeServiceImpact[action]" has a null value in JSON.');
        assert(json.containsKey(r'affected'), 'Required key "NativeServiceImpact[affected]" is missing from JSON.');
        assert(json[r'affected'] != null, 'Required key "NativeServiceImpact[affected]" has a null value in JSON.');
        return true;
      }());

      return NativeServiceImpact(
        instanceUid: mapValueOfType<String>(json, r'instanceUid')!,
        provider: NativeServiceImpactProviderEnum.fromJson(json[r'provider'])!,
        action: NativeServiceImpactActionEnum.fromJson(json[r'action'])!,
        affected: json[r'affected'] is Iterable
            ? (json[r'affected'] as Iterable).cast<String>().toList(growable: false)
            : const [],
        reason: mapValueOfType<String>(json, r'reason'),
      );
    }
    return null;
  }

  static List<NativeServiceImpact> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <NativeServiceImpact>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = NativeServiceImpact.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, NativeServiceImpact> mapFromJson(dynamic json) {
    final map = <String, NativeServiceImpact>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = NativeServiceImpact.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of NativeServiceImpact-objects as value to a dart map
  static Map<String, List<NativeServiceImpact>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<NativeServiceImpact>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = NativeServiceImpact.listFromJson(entry.value, growable: growable,);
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


enum NativeServiceImpactProviderEnum {
  nativesvc._(r'nativesvc'),
  ;

  /// Instantiate a new enum with the provided value.
  const NativeServiceImpactProviderEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [NativeServiceImpactProviderEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static NativeServiceImpactProviderEnum? fromJson(dynamic value) => NativeServiceImpactProviderEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [NativeServiceImpactProviderEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<NativeServiceImpactProviderEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <NativeServiceImpactProviderEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = NativeServiceImpactProviderEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [NativeServiceImpactProviderEnum] to String,
/// and [decode] dynamic data back to [NativeServiceImpactProviderEnum].
class NativeServiceImpactProviderEnumTypeTransformer {
  factory NativeServiceImpactProviderEnumTypeTransformer() => _instance ??= const NativeServiceImpactProviderEnumTypeTransformer._();

  const NativeServiceImpactProviderEnumTypeTransformer._();

  String encode(NativeServiceImpactProviderEnum data) => data._value;

  /// Returns the instance of [NativeServiceImpactProviderEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  NativeServiceImpactProviderEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is NativeServiceImpactProviderEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'nativesvc': return NativeServiceImpactProviderEnum.nativesvc;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static NativeServiceImpactProviderEnumTypeTransformer? _instance;
}



enum NativeServiceImpactActionEnum {
  processPeriodStart._(r'process.start'),
  processPeriodStop._(r'process.stop'),
  ;

  /// Instantiate a new enum with the provided value.
  const NativeServiceImpactActionEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [NativeServiceImpactActionEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static NativeServiceImpactActionEnum? fromJson(dynamic value) => NativeServiceImpactActionEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [NativeServiceImpactActionEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<NativeServiceImpactActionEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <NativeServiceImpactActionEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = NativeServiceImpactActionEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [NativeServiceImpactActionEnum] to String,
/// and [decode] dynamic data back to [NativeServiceImpactActionEnum].
class NativeServiceImpactActionEnumTypeTransformer {
  factory NativeServiceImpactActionEnumTypeTransformer() => _instance ??= const NativeServiceImpactActionEnumTypeTransformer._();

  const NativeServiceImpactActionEnumTypeTransformer._();

  String encode(NativeServiceImpactActionEnum data) => data._value;

  /// Returns the instance of [NativeServiceImpactActionEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  NativeServiceImpactActionEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is NativeServiceImpactActionEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'process.start': return NativeServiceImpactActionEnum.processPeriodStart;
        case r'process.stop': return NativeServiceImpactActionEnum.processPeriodStop;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static NativeServiceImpactActionEnumTypeTransformer? _instance;
}
