//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class AccountSensitiveReauthRequest {
  /// Returns a new [AccountSensitiveReauthRequest] instance.
  AccountSensitiveReauthRequest({
    required this.operation,
    required this.target,
    required this.intent,
    required this.password,
    this.totp,
  });

  /// 服务端敏感操作词表中的操作
  String operation;

  /// 稳定目标标识;自助凭据族恒为会话主体自己的 uid
  String target;

  /// 即将执行的完整变更请求体;凭据值只参与带会话密钥的摘要,不落入票据行;TOTP 码与 passkey setup 等时效/无体动词以 {} 绑定
  Object intent;

  /// 当前登录主体的口令;不记录、不持久化
  String password;

  /// 当前策略要求时的第二因素验证码
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? totp;

  @override
  bool operator ==(Object other) => identical(this, other) || other is AccountSensitiveReauthRequest &&
    other.operation == operation &&
    other.target == target &&
    other.intent == intent &&
    other.password == password &&
    other.totp == totp;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (operation.hashCode) +
    (target.hashCode) +
    (intent.hashCode) +
    (password.hashCode) +
    (totp == null ? 0 : totp!.hashCode);

  @override
  String toString() => 'AccountSensitiveReauthRequest[operation=$operation, target=$target, intent=$intent, password=$password, totp=$totp]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'operation'] = this.operation;
      json[r'target'] = this.target;
      json[r'intent'] = this.intent;
      json[r'password'] = this.password;
    if (this.totp != null) {
      json[r'totp'] = this.totp;
    } else {
      json[r'totp'] = null;
    }
    return json;
  }

  /// Returns a new [AccountSensitiveReauthRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static AccountSensitiveReauthRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'operation'), 'Required key "AccountSensitiveReauthRequest[operation]" is missing from JSON.');
        assert(json[r'operation'] != null, 'Required key "AccountSensitiveReauthRequest[operation]" has a null value in JSON.');
        assert(json.containsKey(r'target'), 'Required key "AccountSensitiveReauthRequest[target]" is missing from JSON.');
        assert(json[r'target'] != null, 'Required key "AccountSensitiveReauthRequest[target]" has a null value in JSON.');
        assert(json.containsKey(r'intent'), 'Required key "AccountSensitiveReauthRequest[intent]" is missing from JSON.');
        assert(json[r'intent'] != null, 'Required key "AccountSensitiveReauthRequest[intent]" has a null value in JSON.');
        assert(json.containsKey(r'password'), 'Required key "AccountSensitiveReauthRequest[password]" is missing from JSON.');
        assert(json[r'password'] != null, 'Required key "AccountSensitiveReauthRequest[password]" has a null value in JSON.');
        return true;
      }());

      return AccountSensitiveReauthRequest(
        operation: mapValueOfType<String>(json, r'operation')!,
        target: mapValueOfType<String>(json, r'target')!,
        intent: mapValueOfType<Object>(json, r'intent')!,
        password: mapValueOfType<String>(json, r'password')!,
        totp: mapValueOfType<String>(json, r'totp'),
      );
    }
    return null;
  }

  static List<AccountSensitiveReauthRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <AccountSensitiveReauthRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = AccountSensitiveReauthRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, AccountSensitiveReauthRequest> mapFromJson(dynamic json) {
    final map = <String, AccountSensitiveReauthRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = AccountSensitiveReauthRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of AccountSensitiveReauthRequest-objects as value to a dart map
  static Map<String, List<AccountSensitiveReauthRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<AccountSensitiveReauthRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = AccountSensitiveReauthRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'operation',
    'target',
    'intent',
    'password',
  };
}
