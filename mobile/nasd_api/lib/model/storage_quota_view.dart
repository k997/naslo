//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class StorageQuotaView {
  /// Returns a new [StorageQuotaView] instance.
  StorageQuotaView({
    required this.uid,
    required this.layer,
    required this.subjectUid,
    required this.scopeUid,
    required this.limitBytes,
    required this.enforcement,
    required this.writeFaceUsable,
    required this.entityVersion,
    this.usage,
  });

  String uid;

  String layer;

  String subjectUid;

  String scopeUid;

  int limitBytes;

  /// 真实执行范围(诚实边界)
  StorageQuotaViewEnforcementEnum enforcement;

  /// 该限额能否被 NAS 写面闸实际施加(naslo-so1g 诚实降级声明)。false = 该层用量观察通道结构性缺席(如 USER 层无 POSIX 属主锚)
  bool writeFaceUsable;

  int entityVersion;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  StorageQuotaUsageView? usage;

  @override
  bool operator ==(Object other) => identical(this, other) || other is StorageQuotaView &&
    other.uid == uid &&
    other.layer == layer &&
    other.subjectUid == subjectUid &&
    other.scopeUid == scopeUid &&
    other.limitBytes == limitBytes &&
    other.enforcement == enforcement &&
    other.writeFaceUsable == writeFaceUsable &&
    other.entityVersion == entityVersion &&
    other.usage == usage;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (uid.hashCode) +
    (layer.hashCode) +
    (subjectUid.hashCode) +
    (scopeUid.hashCode) +
    (limitBytes.hashCode) +
    (enforcement.hashCode) +
    (writeFaceUsable.hashCode) +
    (entityVersion.hashCode) +
    (usage == null ? 0 : usage!.hashCode);

  @override
  String toString() => 'StorageQuotaView[uid=$uid, layer=$layer, subjectUid=$subjectUid, scopeUid=$scopeUid, limitBytes=$limitBytes, enforcement=$enforcement, writeFaceUsable=$writeFaceUsable, entityVersion=$entityVersion, usage=$usage]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'uid'] = this.uid;
      json[r'layer'] = this.layer;
      json[r'subjectUid'] = this.subjectUid;
      json[r'scopeUid'] = this.scopeUid;
      json[r'limitBytes'] = this.limitBytes;
      json[r'enforcement'] = this.enforcement;
      json[r'writeFaceUsable'] = this.writeFaceUsable;
      json[r'entityVersion'] = this.entityVersion;
    if (this.usage != null) {
      json[r'usage'] = this.usage;
    } else {
      json[r'usage'] = null;
    }
    return json;
  }

  /// Returns a new [StorageQuotaView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static StorageQuotaView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'uid'), 'Required key "StorageQuotaView[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "StorageQuotaView[uid]" has a null value in JSON.');
        assert(json.containsKey(r'layer'), 'Required key "StorageQuotaView[layer]" is missing from JSON.');
        assert(json[r'layer'] != null, 'Required key "StorageQuotaView[layer]" has a null value in JSON.');
        assert(json.containsKey(r'subjectUid'), 'Required key "StorageQuotaView[subjectUid]" is missing from JSON.');
        assert(json[r'subjectUid'] != null, 'Required key "StorageQuotaView[subjectUid]" has a null value in JSON.');
        assert(json.containsKey(r'scopeUid'), 'Required key "StorageQuotaView[scopeUid]" is missing from JSON.');
        assert(json[r'scopeUid'] != null, 'Required key "StorageQuotaView[scopeUid]" has a null value in JSON.');
        assert(json.containsKey(r'limitBytes'), 'Required key "StorageQuotaView[limitBytes]" is missing from JSON.');
        assert(json[r'limitBytes'] != null, 'Required key "StorageQuotaView[limitBytes]" has a null value in JSON.');
        assert(json.containsKey(r'enforcement'), 'Required key "StorageQuotaView[enforcement]" is missing from JSON.');
        assert(json[r'enforcement'] != null, 'Required key "StorageQuotaView[enforcement]" has a null value in JSON.');
        assert(json.containsKey(r'writeFaceUsable'), 'Required key "StorageQuotaView[writeFaceUsable]" is missing from JSON.');
        assert(json[r'writeFaceUsable'] != null, 'Required key "StorageQuotaView[writeFaceUsable]" has a null value in JSON.');
        assert(json.containsKey(r'entityVersion'), 'Required key "StorageQuotaView[entityVersion]" is missing from JSON.');
        assert(json[r'entityVersion'] != null, 'Required key "StorageQuotaView[entityVersion]" has a null value in JSON.');
        return true;
      }());

      return StorageQuotaView(
        uid: mapValueOfType<String>(json, r'uid')!,
        layer: mapValueOfType<String>(json, r'layer')!,
        subjectUid: mapValueOfType<String>(json, r'subjectUid')!,
        scopeUid: mapValueOfType<String>(json, r'scopeUid')!,
        limitBytes: mapValueOfType<int>(json, r'limitBytes')!,
        enforcement: StorageQuotaViewEnforcementEnum.fromJson(json[r'enforcement'])!,
        writeFaceUsable: mapValueOfType<bool>(json, r'writeFaceUsable')!,
        entityVersion: mapValueOfType<int>(json, r'entityVersion')!,
        usage: StorageQuotaUsageView.fromJson(json[r'usage']),
      );
    }
    return null;
  }

  static List<StorageQuotaView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <StorageQuotaView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = StorageQuotaView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, StorageQuotaView> mapFromJson(dynamic json) {
    final map = <String, StorageQuotaView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = StorageQuotaView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of StorageQuotaView-objects as value to a dart map
  static Map<String, List<StorageQuotaView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<StorageQuotaView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = StorageQuotaView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'uid',
    'layer',
    'subjectUid',
    'scopeUid',
    'limitBytes',
    'enforcement',
    'writeFaceUsable',
    'entityVersion',
  };
}

/// 真实执行范围(诚实边界)
enum StorageQuotaViewEnforcementEnum {
  BACKEND._(r'BACKEND'),
  NAS_WRITE_FACE._(r'NAS_WRITE_FACE'),
  ;

  /// Instantiate a new enum with the provided value.
  const StorageQuotaViewEnforcementEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [StorageQuotaViewEnforcementEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static StorageQuotaViewEnforcementEnum? fromJson(dynamic value) => StorageQuotaViewEnforcementEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [StorageQuotaViewEnforcementEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<StorageQuotaViewEnforcementEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <StorageQuotaViewEnforcementEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = StorageQuotaViewEnforcementEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [StorageQuotaViewEnforcementEnum] to String,
/// and [decode] dynamic data back to [StorageQuotaViewEnforcementEnum].
class StorageQuotaViewEnforcementEnumTypeTransformer {
  factory StorageQuotaViewEnforcementEnumTypeTransformer() => _instance ??= const StorageQuotaViewEnforcementEnumTypeTransformer._();

  const StorageQuotaViewEnforcementEnumTypeTransformer._();

  String encode(StorageQuotaViewEnforcementEnum data) => data._value;

  /// Returns the instance of [StorageQuotaViewEnforcementEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  StorageQuotaViewEnforcementEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is StorageQuotaViewEnforcementEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'BACKEND': return StorageQuotaViewEnforcementEnum.BACKEND;
        case r'NAS_WRITE_FACE': return StorageQuotaViewEnforcementEnum.NAS_WRITE_FACE;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static StorageQuotaViewEnforcementEnumTypeTransformer? _instance;
}
