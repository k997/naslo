//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class BackupAppComposition {
  /// Returns a new [BackupAppComposition] instance.
  BackupAppComposition({
    required this.kind,
    required this.appUid,
    this.backendInstanceId,
    this.supportedContract,
    required this.artifactVersion,
    required this.recordedVersion,
    this.credentials = const [],
    required this.rawDataSource,
    this.artifact,
    this.external_ = const [],
  });

  BackupAppCompositionKindEnum kind;

  String appUid;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? backendInstanceId;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? supportedContract;

  /// 产物自报/导出窗口观察的版本
  String artifactVersion;

  /// 集成元数据记录的实例版本(与 artifactVersion 强制相等)
  String recordedVersion;

  List<BackupAppCredentialRef> credentials;

  /// 原始数据的捕获根(本点引擎锚定的对象)
  String rawDataSource;

  /// 上游产物事实文档逐字(canonical 单行 JSON;缺席省略)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? artifact;

  List<BackupAppExternalState> external_;

  @override
  bool operator ==(Object other) => identical(this, other) || other is BackupAppComposition &&
    other.kind == kind &&
    other.appUid == appUid &&
    other.backendInstanceId == backendInstanceId &&
    other.supportedContract == supportedContract &&
    other.artifactVersion == artifactVersion &&
    other.recordedVersion == recordedVersion &&
    _deepEquality.equals(other.credentials, credentials) &&
    other.rawDataSource == rawDataSource &&
    other.artifact == artifact &&
    _deepEquality.equals(other.external_, external_);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (kind.hashCode) +
    (appUid.hashCode) +
    (backendInstanceId == null ? 0 : backendInstanceId!.hashCode) +
    (supportedContract == null ? 0 : supportedContract!.hashCode) +
    (artifactVersion.hashCode) +
    (recordedVersion.hashCode) +
    (credentials.hashCode) +
    (rawDataSource.hashCode) +
    (artifact == null ? 0 : artifact!.hashCode) +
    (external_.hashCode);

  @override
  String toString() => 'BackupAppComposition[kind=$kind, appUid=$appUid, backendInstanceId=$backendInstanceId, supportedContract=$supportedContract, artifactVersion=$artifactVersion, recordedVersion=$recordedVersion, credentials=$credentials, rawDataSource=$rawDataSource, artifact=$artifact, external_=$external_]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'kind'] = this.kind;
      json[r'appUid'] = this.appUid;
    if (this.backendInstanceId != null) {
      json[r'backendInstanceId'] = this.backendInstanceId;
    } else {
      json[r'backendInstanceId'] = null;
    }
    if (this.supportedContract != null) {
      json[r'supportedContract'] = this.supportedContract;
    } else {
      json[r'supportedContract'] = null;
    }
      json[r'artifactVersion'] = this.artifactVersion;
      json[r'recordedVersion'] = this.recordedVersion;
      json[r'credentials'] = this.credentials;
      json[r'rawDataSource'] = this.rawDataSource;
    if (this.artifact != null) {
      json[r'artifact'] = this.artifact;
    } else {
      json[r'artifact'] = null;
    }
      json[r'external'] = this.external_;
    return json;
  }

  /// Returns a new [BackupAppComposition] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static BackupAppComposition? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'kind'), 'Required key "BackupAppComposition[kind]" is missing from JSON.');
        assert(json[r'kind'] != null, 'Required key "BackupAppComposition[kind]" has a null value in JSON.');
        assert(json.containsKey(r'appUid'), 'Required key "BackupAppComposition[appUid]" is missing from JSON.');
        assert(json[r'appUid'] != null, 'Required key "BackupAppComposition[appUid]" has a null value in JSON.');
        assert(json.containsKey(r'artifactVersion'), 'Required key "BackupAppComposition[artifactVersion]" is missing from JSON.');
        assert(json[r'artifactVersion'] != null, 'Required key "BackupAppComposition[artifactVersion]" has a null value in JSON.');
        assert(json.containsKey(r'recordedVersion'), 'Required key "BackupAppComposition[recordedVersion]" is missing from JSON.');
        assert(json[r'recordedVersion'] != null, 'Required key "BackupAppComposition[recordedVersion]" has a null value in JSON.');
        assert(json.containsKey(r'credentials'), 'Required key "BackupAppComposition[credentials]" is missing from JSON.');
        assert(json[r'credentials'] != null, 'Required key "BackupAppComposition[credentials]" has a null value in JSON.');
        assert(json.containsKey(r'rawDataSource'), 'Required key "BackupAppComposition[rawDataSource]" is missing from JSON.');
        assert(json[r'rawDataSource'] != null, 'Required key "BackupAppComposition[rawDataSource]" has a null value in JSON.');
        return true;
      }());

      return BackupAppComposition(
        kind: BackupAppCompositionKindEnum.fromJson(json[r'kind'])!,
        appUid: mapValueOfType<String>(json, r'appUid')!,
        backendInstanceId: mapValueOfType<String>(json, r'backendInstanceId'),
        supportedContract: mapValueOfType<String>(json, r'supportedContract'),
        artifactVersion: mapValueOfType<String>(json, r'artifactVersion')!,
        recordedVersion: mapValueOfType<String>(json, r'recordedVersion')!,
        credentials: BackupAppCredentialRef.listFromJson(json[r'credentials']),
        rawDataSource: mapValueOfType<String>(json, r'rawDataSource')!,
        artifact: mapValueOfType<String>(json, r'artifact'),
        external_: BackupAppExternalState.listFromJson(json[r'external']),
      );
    }
    return null;
  }

  static List<BackupAppComposition> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <BackupAppComposition>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = BackupAppComposition.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, BackupAppComposition> mapFromJson(dynamic json) {
    final map = <String, BackupAppComposition>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = BackupAppComposition.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of BackupAppComposition-objects as value to a dart map
  static Map<String, List<BackupAppComposition>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<BackupAppComposition>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = BackupAppComposition.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'kind',
    'appUid',
    'artifactVersion',
    'recordedVersion',
    'credentials',
    'rawDataSource',
  };
}


enum BackupAppCompositionKindEnum {
  jellyfin._(r'jellyfin'),
  immich._(r'immich'),
  ;

  /// Instantiate a new enum with the provided value.
  const BackupAppCompositionKindEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [BackupAppCompositionKindEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static BackupAppCompositionKindEnum? fromJson(dynamic value) => BackupAppCompositionKindEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [BackupAppCompositionKindEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<BackupAppCompositionKindEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <BackupAppCompositionKindEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = BackupAppCompositionKindEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [BackupAppCompositionKindEnum] to String,
/// and [decode] dynamic data back to [BackupAppCompositionKindEnum].
class BackupAppCompositionKindEnumTypeTransformer {
  factory BackupAppCompositionKindEnumTypeTransformer() => _instance ??= const BackupAppCompositionKindEnumTypeTransformer._();

  const BackupAppCompositionKindEnumTypeTransformer._();

  String encode(BackupAppCompositionKindEnum data) => data._value;

  /// Returns the instance of [BackupAppCompositionKindEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  BackupAppCompositionKindEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is BackupAppCompositionKindEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'jellyfin': return BackupAppCompositionKindEnum.jellyfin;
        case r'immich': return BackupAppCompositionKindEnum.immich;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static BackupAppCompositionKindEnumTypeTransformer? _instance;
}
