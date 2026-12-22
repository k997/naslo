//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SharingBindingView {
  /// Returns a new [SharingBindingView] instance.
  SharingBindingView({
    required this.uid,
    required this.folderUid,
    required this.protocol,
    required this.shareName,
    required this.accessSemantics,
    this.config,
    required this.status,
    required this.entityVersion,
    required this.createdAt,
    required this.updatedAt,
  });

  String uid;

  String folderUid;

  String protocol;

  String shareName;

  SharingBindingViewAccessSemanticsEnum accessSemantics;

  /// 协议特有配置对象(canonical 单行 JSON;未记录省略)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? config;

  /// Enabled/Disabled 事实(启停动词 POST .../bindings/{bindingUid}/enable|disable,naslo-lzw)
  String status;

  int entityVersion;

  String createdAt;

  String updatedAt;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SharingBindingView &&
    other.uid == uid &&
    other.folderUid == folderUid &&
    other.protocol == protocol &&
    other.shareName == shareName &&
    other.accessSemantics == accessSemantics &&
    other.config == config &&
    other.status == status &&
    other.entityVersion == entityVersion &&
    other.createdAt == createdAt &&
    other.updatedAt == updatedAt;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (uid.hashCode) +
    (folderUid.hashCode) +
    (protocol.hashCode) +
    (shareName.hashCode) +
    (accessSemantics.hashCode) +
    (config == null ? 0 : config!.hashCode) +
    (status.hashCode) +
    (entityVersion.hashCode) +
    (createdAt.hashCode) +
    (updatedAt.hashCode);

  @override
  String toString() => 'SharingBindingView[uid=$uid, folderUid=$folderUid, protocol=$protocol, shareName=$shareName, accessSemantics=$accessSemantics, config=$config, status=$status, entityVersion=$entityVersion, createdAt=$createdAt, updatedAt=$updatedAt]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'uid'] = this.uid;
      json[r'folderUid'] = this.folderUid;
      json[r'protocol'] = this.protocol;
      json[r'shareName'] = this.shareName;
      json[r'accessSemantics'] = this.accessSemantics;
    if (this.config != null) {
      json[r'config'] = this.config;
    } else {
      json[r'config'] = null;
    }
      json[r'status'] = this.status;
      json[r'entityVersion'] = this.entityVersion;
      json[r'createdAt'] = this.createdAt;
      json[r'updatedAt'] = this.updatedAt;
    return json;
  }

  /// Returns a new [SharingBindingView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SharingBindingView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'uid'), 'Required key "SharingBindingView[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "SharingBindingView[uid]" has a null value in JSON.');
        assert(json.containsKey(r'folderUid'), 'Required key "SharingBindingView[folderUid]" is missing from JSON.');
        assert(json[r'folderUid'] != null, 'Required key "SharingBindingView[folderUid]" has a null value in JSON.');
        assert(json.containsKey(r'protocol'), 'Required key "SharingBindingView[protocol]" is missing from JSON.');
        assert(json[r'protocol'] != null, 'Required key "SharingBindingView[protocol]" has a null value in JSON.');
        assert(json.containsKey(r'shareName'), 'Required key "SharingBindingView[shareName]" is missing from JSON.');
        assert(json[r'shareName'] != null, 'Required key "SharingBindingView[shareName]" has a null value in JSON.');
        assert(json.containsKey(r'accessSemantics'), 'Required key "SharingBindingView[accessSemantics]" is missing from JSON.');
        assert(json[r'accessSemantics'] != null, 'Required key "SharingBindingView[accessSemantics]" has a null value in JSON.');
        assert(json.containsKey(r'status'), 'Required key "SharingBindingView[status]" is missing from JSON.');
        assert(json[r'status'] != null, 'Required key "SharingBindingView[status]" has a null value in JSON.');
        assert(json.containsKey(r'entityVersion'), 'Required key "SharingBindingView[entityVersion]" is missing from JSON.');
        assert(json[r'entityVersion'] != null, 'Required key "SharingBindingView[entityVersion]" has a null value in JSON.');
        assert(json.containsKey(r'createdAt'), 'Required key "SharingBindingView[createdAt]" is missing from JSON.');
        assert(json[r'createdAt'] != null, 'Required key "SharingBindingView[createdAt]" has a null value in JSON.');
        assert(json.containsKey(r'updatedAt'), 'Required key "SharingBindingView[updatedAt]" is missing from JSON.');
        assert(json[r'updatedAt'] != null, 'Required key "SharingBindingView[updatedAt]" has a null value in JSON.');
        return true;
      }());

      return SharingBindingView(
        uid: mapValueOfType<String>(json, r'uid')!,
        folderUid: mapValueOfType<String>(json, r'folderUid')!,
        protocol: mapValueOfType<String>(json, r'protocol')!,
        shareName: mapValueOfType<String>(json, r'shareName')!,
        accessSemantics: SharingBindingViewAccessSemanticsEnum.fromJson(json[r'accessSemantics'])!,
        config: mapValueOfType<String>(json, r'config'),
        status: mapValueOfType<String>(json, r'status')!,
        entityVersion: mapValueOfType<int>(json, r'entityVersion')!,
        createdAt: mapValueOfType<String>(json, r'createdAt')!,
        updatedAt: mapValueOfType<String>(json, r'updatedAt')!,
      );
    }
    return null;
  }

  static List<SharingBindingView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingBindingView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingBindingView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SharingBindingView> mapFromJson(dynamic json) {
    final map = <String, SharingBindingView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SharingBindingView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SharingBindingView-objects as value to a dart map
  static Map<String, List<SharingBindingView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SharingBindingView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SharingBindingView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'uid',
    'folderUid',
    'protocol',
    'shareName',
    'accessSemantics',
    'status',
    'entityVersion',
    'createdAt',
    'updatedAt',
  };
}


enum SharingBindingViewAccessSemanticsEnum {
  NATIVE._(r'NATIVE'),
  POSIX_PORTABLE._(r'POSIX_PORTABLE'),
  WINDOWS_ACL._(r'WINDOWS_ACL'),
  ;

  /// Instantiate a new enum with the provided value.
  const SharingBindingViewAccessSemanticsEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [SharingBindingViewAccessSemanticsEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static SharingBindingViewAccessSemanticsEnum? fromJson(dynamic value) => SharingBindingViewAccessSemanticsEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [SharingBindingViewAccessSemanticsEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<SharingBindingViewAccessSemanticsEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingBindingViewAccessSemanticsEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingBindingViewAccessSemanticsEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [SharingBindingViewAccessSemanticsEnum] to String,
/// and [decode] dynamic data back to [SharingBindingViewAccessSemanticsEnum].
class SharingBindingViewAccessSemanticsEnumTypeTransformer {
  factory SharingBindingViewAccessSemanticsEnumTypeTransformer() => _instance ??= const SharingBindingViewAccessSemanticsEnumTypeTransformer._();

  const SharingBindingViewAccessSemanticsEnumTypeTransformer._();

  String encode(SharingBindingViewAccessSemanticsEnum data) => data._value;

  /// Returns the instance of [SharingBindingViewAccessSemanticsEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  SharingBindingViewAccessSemanticsEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is SharingBindingViewAccessSemanticsEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'NATIVE': return SharingBindingViewAccessSemanticsEnum.NATIVE;
        case r'POSIX_PORTABLE': return SharingBindingViewAccessSemanticsEnum.POSIX_PORTABLE;
        case r'WINDOWS_ACL': return SharingBindingViewAccessSemanticsEnum.WINDOWS_ACL;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static SharingBindingViewAccessSemanticsEnumTypeTransformer? _instance;
}
