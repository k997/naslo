//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SyncEndpointCreate {
  /// Returns a new [SyncEndpointCreate] instance.
  SyncEndpointCreate({
    required this.name,
    required this.host,
    required this.port,
    required this.username,
    required this.authMethod,
    this.password,
    this.privateKeyPem,
    this.keyPassphrase,
    required this.hostKeyFingerprint,
    this.root,
  });

  String name;

  String host;

  /// Minimum value: 1
  /// Maximum value: 65535
  int port;

  String username;

  SyncEndpointCreateAuthMethodEnum authMethod;

  /// PASSWORD 必携;密封入库,响应永不回显
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? password;

  /// PRIVATE_KEY 必携(PEM);密封入库
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? privateKeyPem;

  /// 可选
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? keyPassphrase;

  /// TOFU:操作员首连观察的 SHA256: 指纹;平台不盲采首连指纹
  String hostKeyFingerprint;

  /// 空 = 服务端默认目录
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? root;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SyncEndpointCreate &&
    other.name == name &&
    other.host == host &&
    other.port == port &&
    other.username == username &&
    other.authMethod == authMethod &&
    other.password == password &&
    other.privateKeyPem == privateKeyPem &&
    other.keyPassphrase == keyPassphrase &&
    other.hostKeyFingerprint == hostKeyFingerprint &&
    other.root == root;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (name.hashCode) +
    (host.hashCode) +
    (port.hashCode) +
    (username.hashCode) +
    (authMethod.hashCode) +
    (password == null ? 0 : password!.hashCode) +
    (privateKeyPem == null ? 0 : privateKeyPem!.hashCode) +
    (keyPassphrase == null ? 0 : keyPassphrase!.hashCode) +
    (hostKeyFingerprint.hashCode) +
    (root == null ? 0 : root!.hashCode);

  @override
  String toString() => 'SyncEndpointCreate[name=$name, host=$host, port=$port, username=$username, authMethod=$authMethod, password=<redacted>, privateKeyPem=<redacted>, keyPassphrase=<redacted>, hostKeyFingerprint=$hostKeyFingerprint, root=$root]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'name'] = this.name;
      json[r'host'] = this.host;
      json[r'port'] = this.port;
      json[r'username'] = this.username;
      json[r'authMethod'] = this.authMethod;
    if (this.password != null) {
      json[r'password'] = this.password;
    } else {
      json[r'password'] = null;
    }
    if (this.privateKeyPem != null) {
      json[r'privateKeyPem'] = this.privateKeyPem;
    } else {
      json[r'privateKeyPem'] = null;
    }
    if (this.keyPassphrase != null) {
      json[r'keyPassphrase'] = this.keyPassphrase;
    } else {
      json[r'keyPassphrase'] = null;
    }
      json[r'hostKeyFingerprint'] = this.hostKeyFingerprint;
    if (this.root != null) {
      json[r'root'] = this.root;
    } else {
      json[r'root'] = null;
    }
    return json;
  }

  /// Returns a new [SyncEndpointCreate] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SyncEndpointCreate? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'name'), 'Required key "SyncEndpointCreate[name]" is missing from JSON.');
        assert(json[r'name'] != null, 'Required key "SyncEndpointCreate[name]" has a null value in JSON.');
        assert(json.containsKey(r'host'), 'Required key "SyncEndpointCreate[host]" is missing from JSON.');
        assert(json[r'host'] != null, 'Required key "SyncEndpointCreate[host]" has a null value in JSON.');
        assert(json.containsKey(r'port'), 'Required key "SyncEndpointCreate[port]" is missing from JSON.');
        assert(json[r'port'] != null, 'Required key "SyncEndpointCreate[port]" has a null value in JSON.');
        assert(json.containsKey(r'username'), 'Required key "SyncEndpointCreate[username]" is missing from JSON.');
        assert(json[r'username'] != null, 'Required key "SyncEndpointCreate[username]" has a null value in JSON.');
        assert(json.containsKey(r'authMethod'), 'Required key "SyncEndpointCreate[authMethod]" is missing from JSON.');
        assert(json[r'authMethod'] != null, 'Required key "SyncEndpointCreate[authMethod]" has a null value in JSON.');
        assert(json.containsKey(r'hostKeyFingerprint'), 'Required key "SyncEndpointCreate[hostKeyFingerprint]" is missing from JSON.');
        assert(json[r'hostKeyFingerprint'] != null, 'Required key "SyncEndpointCreate[hostKeyFingerprint]" has a null value in JSON.');
        return true;
      }());

      return SyncEndpointCreate(
        name: mapValueOfType<String>(json, r'name')!,
        host: mapValueOfType<String>(json, r'host')!,
        port: mapValueOfType<int>(json, r'port')!,
        username: mapValueOfType<String>(json, r'username')!,
        authMethod: SyncEndpointCreateAuthMethodEnum.fromJson(json[r'authMethod'])!,
        password: mapValueOfType<String>(json, r'password'),
        privateKeyPem: mapValueOfType<String>(json, r'privateKeyPem'),
        keyPassphrase: mapValueOfType<String>(json, r'keyPassphrase'),
        hostKeyFingerprint: mapValueOfType<String>(json, r'hostKeyFingerprint')!,
        root: mapValueOfType<String>(json, r'root'),
      );
    }
    return null;
  }

  static List<SyncEndpointCreate> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SyncEndpointCreate>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SyncEndpointCreate.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SyncEndpointCreate> mapFromJson(dynamic json) {
    final map = <String, SyncEndpointCreate>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SyncEndpointCreate.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SyncEndpointCreate-objects as value to a dart map
  static Map<String, List<SyncEndpointCreate>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SyncEndpointCreate>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SyncEndpointCreate.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'name',
    'host',
    'port',
    'username',
    'authMethod',
    'hostKeyFingerprint',
  };
}


enum SyncEndpointCreateAuthMethodEnum {
  PASSWORD._(r'PASSWORD'),
  PRIVATE_KEY._(r'PRIVATE_KEY'),
  ;

  /// Instantiate a new enum with the provided value.
  const SyncEndpointCreateAuthMethodEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [SyncEndpointCreateAuthMethodEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static SyncEndpointCreateAuthMethodEnum? fromJson(dynamic value) => SyncEndpointCreateAuthMethodEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [SyncEndpointCreateAuthMethodEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<SyncEndpointCreateAuthMethodEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SyncEndpointCreateAuthMethodEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SyncEndpointCreateAuthMethodEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [SyncEndpointCreateAuthMethodEnum] to String,
/// and [decode] dynamic data back to [SyncEndpointCreateAuthMethodEnum].
class SyncEndpointCreateAuthMethodEnumTypeTransformer {
  factory SyncEndpointCreateAuthMethodEnumTypeTransformer() => _instance ??= const SyncEndpointCreateAuthMethodEnumTypeTransformer._();

  const SyncEndpointCreateAuthMethodEnumTypeTransformer._();

  String encode(SyncEndpointCreateAuthMethodEnum data) => data._value;

  /// Returns the instance of [SyncEndpointCreateAuthMethodEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  SyncEndpointCreateAuthMethodEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is SyncEndpointCreateAuthMethodEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'PASSWORD': return SyncEndpointCreateAuthMethodEnum.PASSWORD;
        case r'PRIVATE_KEY': return SyncEndpointCreateAuthMethodEnum.PRIVATE_KEY;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static SyncEndpointCreateAuthMethodEnumTypeTransformer? _instance;
}
