//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SharingS3GatewayPlanRequest {
  /// Returns a new [SharingS3GatewayPlanRequest] instance.
  SharingS3GatewayPlanRequest({
    this.expectedPlanDigest,
    this.rootAccessKey,
    this.rootSecretKey,
    this.probeTLSInsecure,
    required this.endpoint,
    this.adminEndpoint,
    required this.region,
    this.healthPath,
    required this.metadata,
    this.sidecarDir,
    this.readOnly,
    this.bucketLinks,
    this.versioningDir,
    required this.tls,
    this.buckets = const [],
  });

  /// 基线缝(调用方最后读回的落盘 digest;空 = 首落盘)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? expectedPlanDigest;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? rootAccessKey;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? rootSecretKey;

  /// 探测通道的证书核验声明(自签网关装配显式声明;不声明时自签网关的协议面如实 Unknown)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  bool? probeTLSInsecure;

  SharingS3GatewayEndpoint endpoint;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  SharingS3GatewayEndpoint? adminEndpoint;

  /// SigV4 region(每个请求签名的一半
  String region;

  /// 健康端点路径(如 /health;缺席 = L1 退化为 TCP 端口证明)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? healthPath;

  /// 对象元数据存放声明(实机三态;缺席不回填默认)
  SharingS3GatewayPlanRequestMetadataEnum metadata;

  /// metadata=sidecar 时的外置目录(其余模式必须为空)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? sidecarDir;

  /// 网关级只读轴(实机:root 也被拒 PutObject)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  bool? readOnly;

  /// 符号链接 bucket 是否算 bucket(实机:开启后也只认网关根内可解析的链接)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  bool? bucketLinks;

  /// 版本化根(显式选入;实机:必须网关根外,根内目录网关拒绝启动)。缺席 = 版本化能力未选入
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? versioningDir;

  SharingS3GatewayTLS tls;

  List<SharingS3GatewayBucket> buckets;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SharingS3GatewayPlanRequest &&
    other.expectedPlanDigest == expectedPlanDigest &&
    other.rootAccessKey == rootAccessKey &&
    other.rootSecretKey == rootSecretKey &&
    other.probeTLSInsecure == probeTLSInsecure &&
    other.endpoint == endpoint &&
    other.adminEndpoint == adminEndpoint &&
    other.region == region &&
    other.healthPath == healthPath &&
    other.metadata == metadata &&
    other.sidecarDir == sidecarDir &&
    other.readOnly == readOnly &&
    other.bucketLinks == bucketLinks &&
    other.versioningDir == versioningDir &&
    other.tls == tls &&
    _deepEquality.equals(other.buckets, buckets);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (expectedPlanDigest == null ? 0 : expectedPlanDigest!.hashCode) +
    (rootAccessKey == null ? 0 : rootAccessKey!.hashCode) +
    (rootSecretKey == null ? 0 : rootSecretKey!.hashCode) +
    (probeTLSInsecure == null ? 0 : probeTLSInsecure!.hashCode) +
    (endpoint.hashCode) +
    (adminEndpoint == null ? 0 : adminEndpoint!.hashCode) +
    (region.hashCode) +
    (healthPath == null ? 0 : healthPath!.hashCode) +
    (metadata.hashCode) +
    (sidecarDir == null ? 0 : sidecarDir!.hashCode) +
    (readOnly == null ? 0 : readOnly!.hashCode) +
    (bucketLinks == null ? 0 : bucketLinks!.hashCode) +
    (versioningDir == null ? 0 : versioningDir!.hashCode) +
    (tls.hashCode) +
    (buckets.hashCode);

  @override
  String toString() => 'SharingS3GatewayPlanRequest[expectedPlanDigest=$expectedPlanDigest, rootAccessKey=$rootAccessKey, rootSecretKey=$rootSecretKey, probeTLSInsecure=$probeTLSInsecure, endpoint=$endpoint, adminEndpoint=$adminEndpoint, region=$region, healthPath=$healthPath, metadata=$metadata, sidecarDir=$sidecarDir, readOnly=$readOnly, bucketLinks=$bucketLinks, versioningDir=$versioningDir, tls=$tls, buckets=$buckets]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
    if (this.expectedPlanDigest != null) {
      json[r'expectedPlanDigest'] = this.expectedPlanDigest;
    } else {
      json[r'expectedPlanDigest'] = null;
    }
    if (this.rootAccessKey != null) {
      json[r'rootAccessKey'] = this.rootAccessKey;
    } else {
      json[r'rootAccessKey'] = null;
    }
    if (this.rootSecretKey != null) {
      json[r'rootSecretKey'] = this.rootSecretKey;
    } else {
      json[r'rootSecretKey'] = null;
    }
    if (this.probeTLSInsecure != null) {
      json[r'probeTLSInsecure'] = this.probeTLSInsecure;
    } else {
      json[r'probeTLSInsecure'] = null;
    }
      json[r'endpoint'] = this.endpoint;
    if (this.adminEndpoint != null) {
      json[r'adminEndpoint'] = this.adminEndpoint;
    } else {
      json[r'adminEndpoint'] = null;
    }
      json[r'region'] = this.region;
    if (this.healthPath != null) {
      json[r'healthPath'] = this.healthPath;
    } else {
      json[r'healthPath'] = null;
    }
      json[r'metadata'] = this.metadata;
    if (this.sidecarDir != null) {
      json[r'sidecarDir'] = this.sidecarDir;
    } else {
      json[r'sidecarDir'] = null;
    }
    if (this.readOnly != null) {
      json[r'readOnly'] = this.readOnly;
    } else {
      json[r'readOnly'] = null;
    }
    if (this.bucketLinks != null) {
      json[r'bucketLinks'] = this.bucketLinks;
    } else {
      json[r'bucketLinks'] = null;
    }
    if (this.versioningDir != null) {
      json[r'versioningDir'] = this.versioningDir;
    } else {
      json[r'versioningDir'] = null;
    }
      json[r'tls'] = this.tls;
      json[r'buckets'] = this.buckets;
    return json;
  }

  /// Returns a new [SharingS3GatewayPlanRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SharingS3GatewayPlanRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'endpoint'), 'Required key "SharingS3GatewayPlanRequest[endpoint]" is missing from JSON.');
        assert(json[r'endpoint'] != null, 'Required key "SharingS3GatewayPlanRequest[endpoint]" has a null value in JSON.');
        assert(json.containsKey(r'region'), 'Required key "SharingS3GatewayPlanRequest[region]" is missing from JSON.');
        assert(json[r'region'] != null, 'Required key "SharingS3GatewayPlanRequest[region]" has a null value in JSON.');
        assert(json.containsKey(r'metadata'), 'Required key "SharingS3GatewayPlanRequest[metadata]" is missing from JSON.');
        assert(json[r'metadata'] != null, 'Required key "SharingS3GatewayPlanRequest[metadata]" has a null value in JSON.');
        assert(json.containsKey(r'tls'), 'Required key "SharingS3GatewayPlanRequest[tls]" is missing from JSON.');
        assert(json[r'tls'] != null, 'Required key "SharingS3GatewayPlanRequest[tls]" has a null value in JSON.');
        assert(json.containsKey(r'buckets'), 'Required key "SharingS3GatewayPlanRequest[buckets]" is missing from JSON.');
        assert(json[r'buckets'] != null, 'Required key "SharingS3GatewayPlanRequest[buckets]" has a null value in JSON.');
        return true;
      }());

      return SharingS3GatewayPlanRequest(
        expectedPlanDigest: mapValueOfType<String>(json, r'expectedPlanDigest'),
        rootAccessKey: mapValueOfType<String>(json, r'rootAccessKey'),
        rootSecretKey: mapValueOfType<String>(json, r'rootSecretKey'),
        probeTLSInsecure: mapValueOfType<bool>(json, r'probeTLSInsecure'),
        endpoint: SharingS3GatewayEndpoint.fromJson(json[r'endpoint'])!,
        adminEndpoint: SharingS3GatewayEndpoint.fromJson(json[r'adminEndpoint']),
        region: mapValueOfType<String>(json, r'region')!,
        healthPath: mapValueOfType<String>(json, r'healthPath'),
        metadata: SharingS3GatewayPlanRequestMetadataEnum.fromJson(json[r'metadata'])!,
        sidecarDir: mapValueOfType<String>(json, r'sidecarDir'),
        readOnly: mapValueOfType<bool>(json, r'readOnly'),
        bucketLinks: mapValueOfType<bool>(json, r'bucketLinks'),
        versioningDir: mapValueOfType<String>(json, r'versioningDir'),
        tls: SharingS3GatewayTLS.fromJson(json[r'tls'])!,
        buckets: SharingS3GatewayBucket.listFromJson(json[r'buckets']),
      );
    }
    return null;
  }

  static List<SharingS3GatewayPlanRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingS3GatewayPlanRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingS3GatewayPlanRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SharingS3GatewayPlanRequest> mapFromJson(dynamic json) {
    final map = <String, SharingS3GatewayPlanRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SharingS3GatewayPlanRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SharingS3GatewayPlanRequest-objects as value to a dart map
  static Map<String, List<SharingS3GatewayPlanRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SharingS3GatewayPlanRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SharingS3GatewayPlanRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'endpoint',
    'region',
    'metadata',
    'tls',
    'buckets',
  };
}

/// 对象元数据存放声明(实机三态;缺席不回填默认)
enum SharingS3GatewayPlanRequestMetadataEnum {
  xattr._(r'xattr'),
  sidecar._(r'sidecar'),
  nometa._(r'nometa'),
  ;

  /// Instantiate a new enum with the provided value.
  const SharingS3GatewayPlanRequestMetadataEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [SharingS3GatewayPlanRequestMetadataEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static SharingS3GatewayPlanRequestMetadataEnum? fromJson(dynamic value) => SharingS3GatewayPlanRequestMetadataEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [SharingS3GatewayPlanRequestMetadataEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<SharingS3GatewayPlanRequestMetadataEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingS3GatewayPlanRequestMetadataEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingS3GatewayPlanRequestMetadataEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [SharingS3GatewayPlanRequestMetadataEnum] to String,
/// and [decode] dynamic data back to [SharingS3GatewayPlanRequestMetadataEnum].
class SharingS3GatewayPlanRequestMetadataEnumTypeTransformer {
  factory SharingS3GatewayPlanRequestMetadataEnumTypeTransformer() => _instance ??= const SharingS3GatewayPlanRequestMetadataEnumTypeTransformer._();

  const SharingS3GatewayPlanRequestMetadataEnumTypeTransformer._();

  String encode(SharingS3GatewayPlanRequestMetadataEnum data) => data._value;

  /// Returns the instance of [SharingS3GatewayPlanRequestMetadataEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  SharingS3GatewayPlanRequestMetadataEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is SharingS3GatewayPlanRequestMetadataEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'xattr': return SharingS3GatewayPlanRequestMetadataEnum.xattr;
        case r'sidecar': return SharingS3GatewayPlanRequestMetadataEnum.sidecar;
        case r'nometa': return SharingS3GatewayPlanRequestMetadataEnum.nometa;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static SharingS3GatewayPlanRequestMetadataEnumTypeTransformer? _instance;
}
