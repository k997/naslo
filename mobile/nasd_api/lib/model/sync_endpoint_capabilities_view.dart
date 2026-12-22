//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SyncEndpointCapabilitiesView {
  /// Returns a new [SyncEndpointCapabilitiesView] instance.
  SyncEndpointCapabilitiesView({
    required this.uid,
    required this.verdict,
    this.capabilities,
    this.modeGates = const [],
    this.detail,
  });

  String uid;

  /// 三态——证实/可达但端点类不支持(确定性能力裁决)/其余一切(瞬态,没有能力裁决)
  SyncEndpointCapabilitiesViewVerdictEnum verdict;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  SyncEndpointCapabilityFacts? capabilities;

  /// 模式禁用矩阵逐行(域 CapabilityModeMatrix 投影;PROVEN 必携)
  List<SyncModeGate> modeGates;

  /// 未证实的 typed 原因(如 SFTP_HOST_KEY_MISMATCH);PROVEN 省略
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? detail;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SyncEndpointCapabilitiesView &&
    other.uid == uid &&
    other.verdict == verdict &&
    other.capabilities == capabilities &&
    _deepEquality.equals(other.modeGates, modeGates) &&
    other.detail == detail;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (uid.hashCode) +
    (verdict.hashCode) +
    (capabilities == null ? 0 : capabilities!.hashCode) +
    (modeGates.hashCode) +
    (detail == null ? 0 : detail!.hashCode);

  @override
  String toString() => 'SyncEndpointCapabilitiesView[uid=$uid, verdict=$verdict, capabilities=$capabilities, modeGates=$modeGates, detail=$detail]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'uid'] = this.uid;
      json[r'verdict'] = this.verdict;
    if (this.capabilities != null) {
      json[r'capabilities'] = this.capabilities;
    } else {
      json[r'capabilities'] = null;
    }
      json[r'modeGates'] = this.modeGates;
    if (this.detail != null) {
      json[r'detail'] = this.detail;
    } else {
      json[r'detail'] = null;
    }
    return json;
  }

  /// Returns a new [SyncEndpointCapabilitiesView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SyncEndpointCapabilitiesView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'uid'), 'Required key "SyncEndpointCapabilitiesView[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "SyncEndpointCapabilitiesView[uid]" has a null value in JSON.');
        assert(json.containsKey(r'verdict'), 'Required key "SyncEndpointCapabilitiesView[verdict]" is missing from JSON.');
        assert(json[r'verdict'] != null, 'Required key "SyncEndpointCapabilitiesView[verdict]" has a null value in JSON.');
        return true;
      }());

      return SyncEndpointCapabilitiesView(
        uid: mapValueOfType<String>(json, r'uid')!,
        verdict: SyncEndpointCapabilitiesViewVerdictEnum.fromJson(json[r'verdict'])!,
        capabilities: SyncEndpointCapabilityFacts.fromJson(json[r'capabilities']),
        modeGates: SyncModeGate.listFromJson(json[r'modeGates']),
        detail: mapValueOfType<String>(json, r'detail'),
      );
    }
    return null;
  }

  static List<SyncEndpointCapabilitiesView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SyncEndpointCapabilitiesView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SyncEndpointCapabilitiesView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SyncEndpointCapabilitiesView> mapFromJson(dynamic json) {
    final map = <String, SyncEndpointCapabilitiesView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SyncEndpointCapabilitiesView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SyncEndpointCapabilitiesView-objects as value to a dart map
  static Map<String, List<SyncEndpointCapabilitiesView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SyncEndpointCapabilitiesView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SyncEndpointCapabilitiesView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'uid',
    'verdict',
  };
}

/// 三态——证实/可达但端点类不支持(确定性能力裁决)/其余一切(瞬态,没有能力裁决)
enum SyncEndpointCapabilitiesViewVerdictEnum {
  CAPABILITIES_PROVEN._(r'CAPABILITIES_PROVEN'),
  ENDPOINT_CAPABILITY_UNSUPPORTED._(r'ENDPOINT_CAPABILITY_UNSUPPORTED'),
  ENDPOINT_UNAVAILABLE._(r'ENDPOINT_UNAVAILABLE'),
  ;

  /// Instantiate a new enum with the provided value.
  const SyncEndpointCapabilitiesViewVerdictEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [SyncEndpointCapabilitiesViewVerdictEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static SyncEndpointCapabilitiesViewVerdictEnum? fromJson(dynamic value) => SyncEndpointCapabilitiesViewVerdictEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [SyncEndpointCapabilitiesViewVerdictEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<SyncEndpointCapabilitiesViewVerdictEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SyncEndpointCapabilitiesViewVerdictEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SyncEndpointCapabilitiesViewVerdictEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [SyncEndpointCapabilitiesViewVerdictEnum] to String,
/// and [decode] dynamic data back to [SyncEndpointCapabilitiesViewVerdictEnum].
class SyncEndpointCapabilitiesViewVerdictEnumTypeTransformer {
  factory SyncEndpointCapabilitiesViewVerdictEnumTypeTransformer() => _instance ??= const SyncEndpointCapabilitiesViewVerdictEnumTypeTransformer._();

  const SyncEndpointCapabilitiesViewVerdictEnumTypeTransformer._();

  String encode(SyncEndpointCapabilitiesViewVerdictEnum data) => data._value;

  /// Returns the instance of [SyncEndpointCapabilitiesViewVerdictEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  SyncEndpointCapabilitiesViewVerdictEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is SyncEndpointCapabilitiesViewVerdictEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'CAPABILITIES_PROVEN': return SyncEndpointCapabilitiesViewVerdictEnum.CAPABILITIES_PROVEN;
        case r'ENDPOINT_CAPABILITY_UNSUPPORTED': return SyncEndpointCapabilitiesViewVerdictEnum.ENDPOINT_CAPABILITY_UNSUPPORTED;
        case r'ENDPOINT_UNAVAILABLE': return SyncEndpointCapabilitiesViewVerdictEnum.ENDPOINT_UNAVAILABLE;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static SyncEndpointCapabilitiesViewVerdictEnumTypeTransformer? _instance;
}
