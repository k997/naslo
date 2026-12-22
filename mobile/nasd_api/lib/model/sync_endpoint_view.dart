//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SyncEndpointView {
  /// Returns a new [SyncEndpointView] instance.
  SyncEndpointView({
    required this.uid,
    required this.name,
    required this.host,
    required this.port,
    required this.username,
    required this.authMethod,
    required this.hostKeyFingerprint,
    this.root,
    required this.createdAt,
    required this.updatedAt,
  });

  String uid;

  String name;

  String host;

  int port;

  String username;

  SyncEndpointViewAuthMethodEnum authMethod;

  /// SHA256:<base64>(TOFU 钉扎的落库事实)
  String hostKeyFingerprint;

  /// 端点在远端的根目录;空 = 服务端默认目录
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? root;

  String createdAt;

  String updatedAt;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SyncEndpointView &&
    other.uid == uid &&
    other.name == name &&
    other.host == host &&
    other.port == port &&
    other.username == username &&
    other.authMethod == authMethod &&
    other.hostKeyFingerprint == hostKeyFingerprint &&
    other.root == root &&
    other.createdAt == createdAt &&
    other.updatedAt == updatedAt;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (uid.hashCode) +
    (name.hashCode) +
    (host.hashCode) +
    (port.hashCode) +
    (username.hashCode) +
    (authMethod.hashCode) +
    (hostKeyFingerprint.hashCode) +
    (root == null ? 0 : root!.hashCode) +
    (createdAt.hashCode) +
    (updatedAt.hashCode);

  @override
  String toString() => 'SyncEndpointView[uid=$uid, name=$name, host=$host, port=$port, username=$username, authMethod=$authMethod, hostKeyFingerprint=$hostKeyFingerprint, root=$root, createdAt=$createdAt, updatedAt=$updatedAt]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'uid'] = this.uid;
      json[r'name'] = this.name;
      json[r'host'] = this.host;
      json[r'port'] = this.port;
      json[r'username'] = this.username;
      json[r'authMethod'] = this.authMethod;
      json[r'hostKeyFingerprint'] = this.hostKeyFingerprint;
    if (this.root != null) {
      json[r'root'] = this.root;
    } else {
      json[r'root'] = null;
    }
      json[r'createdAt'] = this.createdAt;
      json[r'updatedAt'] = this.updatedAt;
    return json;
  }

  /// Returns a new [SyncEndpointView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SyncEndpointView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'uid'), 'Required key "SyncEndpointView[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "SyncEndpointView[uid]" has a null value in JSON.');
        assert(json.containsKey(r'name'), 'Required key "SyncEndpointView[name]" is missing from JSON.');
        assert(json[r'name'] != null, 'Required key "SyncEndpointView[name]" has a null value in JSON.');
        assert(json.containsKey(r'host'), 'Required key "SyncEndpointView[host]" is missing from JSON.');
        assert(json[r'host'] != null, 'Required key "SyncEndpointView[host]" has a null value in JSON.');
        assert(json.containsKey(r'port'), 'Required key "SyncEndpointView[port]" is missing from JSON.');
        assert(json[r'port'] != null, 'Required key "SyncEndpointView[port]" has a null value in JSON.');
        assert(json.containsKey(r'username'), 'Required key "SyncEndpointView[username]" is missing from JSON.');
        assert(json[r'username'] != null, 'Required key "SyncEndpointView[username]" has a null value in JSON.');
        assert(json.containsKey(r'authMethod'), 'Required key "SyncEndpointView[authMethod]" is missing from JSON.');
        assert(json[r'authMethod'] != null, 'Required key "SyncEndpointView[authMethod]" has a null value in JSON.');
        assert(json.containsKey(r'hostKeyFingerprint'), 'Required key "SyncEndpointView[hostKeyFingerprint]" is missing from JSON.');
        assert(json[r'hostKeyFingerprint'] != null, 'Required key "SyncEndpointView[hostKeyFingerprint]" has a null value in JSON.');
        assert(json.containsKey(r'createdAt'), 'Required key "SyncEndpointView[createdAt]" is missing from JSON.');
        assert(json[r'createdAt'] != null, 'Required key "SyncEndpointView[createdAt]" has a null value in JSON.');
        assert(json.containsKey(r'updatedAt'), 'Required key "SyncEndpointView[updatedAt]" is missing from JSON.');
        assert(json[r'updatedAt'] != null, 'Required key "SyncEndpointView[updatedAt]" has a null value in JSON.');
        return true;
      }());

      return SyncEndpointView(
        uid: mapValueOfType<String>(json, r'uid')!,
        name: mapValueOfType<String>(json, r'name')!,
        host: mapValueOfType<String>(json, r'host')!,
        port: mapValueOfType<int>(json, r'port')!,
        username: mapValueOfType<String>(json, r'username')!,
        authMethod: SyncEndpointViewAuthMethodEnum.fromJson(json[r'authMethod'])!,
        hostKeyFingerprint: mapValueOfType<String>(json, r'hostKeyFingerprint')!,
        root: mapValueOfType<String>(json, r'root'),
        createdAt: mapValueOfType<String>(json, r'createdAt')!,
        updatedAt: mapValueOfType<String>(json, r'updatedAt')!,
      );
    }
    return null;
  }

  static List<SyncEndpointView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SyncEndpointView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SyncEndpointView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SyncEndpointView> mapFromJson(dynamic json) {
    final map = <String, SyncEndpointView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SyncEndpointView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SyncEndpointView-objects as value to a dart map
  static Map<String, List<SyncEndpointView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SyncEndpointView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SyncEndpointView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'uid',
    'name',
    'host',
    'port',
    'username',
    'authMethod',
    'hostKeyFingerprint',
    'createdAt',
    'updatedAt',
  };
}


enum SyncEndpointViewAuthMethodEnum {
  PASSWORD._(r'PASSWORD'),
  PRIVATE_KEY._(r'PRIVATE_KEY'),
  ;

  /// Instantiate a new enum with the provided value.
  const SyncEndpointViewAuthMethodEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [SyncEndpointViewAuthMethodEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static SyncEndpointViewAuthMethodEnum? fromJson(dynamic value) => SyncEndpointViewAuthMethodEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [SyncEndpointViewAuthMethodEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<SyncEndpointViewAuthMethodEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SyncEndpointViewAuthMethodEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SyncEndpointViewAuthMethodEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [SyncEndpointViewAuthMethodEnum] to String,
/// and [decode] dynamic data back to [SyncEndpointViewAuthMethodEnum].
class SyncEndpointViewAuthMethodEnumTypeTransformer {
  factory SyncEndpointViewAuthMethodEnumTypeTransformer() => _instance ??= const SyncEndpointViewAuthMethodEnumTypeTransformer._();

  const SyncEndpointViewAuthMethodEnumTypeTransformer._();

  String encode(SyncEndpointViewAuthMethodEnum data) => data._value;

  /// Returns the instance of [SyncEndpointViewAuthMethodEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  SyncEndpointViewAuthMethodEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is SyncEndpointViewAuthMethodEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'PASSWORD': return SyncEndpointViewAuthMethodEnum.PASSWORD;
        case r'PRIVATE_KEY': return SyncEndpointViewAuthMethodEnum.PRIVATE_KEY;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static SyncEndpointViewAuthMethodEnumTypeTransformer? _instance;
}
