//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class NetworkFirewallRule {
  /// Returns a new [NetworkFirewallRule] instance.
  NetworkFirewallRule({
    required this.id,
    required this.direction,
    required this.action,
    required this.proto,
    this.port,
    this.source_,
    this.dest,
    this.comment,
  });

  /// 规则 ID([a-z0-9-],1..64;铸造时进 nft comment 凭证)
  String id;

  NetworkFirewallRuleDirectionEnum direction;

  NetworkFirewallRuleActionEnum action;

  NetworkFirewallRuleProtoEnum proto;

  /// 单端口或有序区间(5005-5006);proto=any 时禁止
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? port;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? source_;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? dest;

  /// 人读备注(台账语义;nft comment 槽由铸造凭证占用)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? comment;

  @override
  bool operator ==(Object other) => identical(this, other) || other is NetworkFirewallRule &&
    other.id == id &&
    other.direction == direction &&
    other.action == action &&
    other.proto == proto &&
    other.port == port &&
    other.source_ == source_ &&
    other.dest == dest &&
    other.comment == comment;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (id.hashCode) +
    (direction.hashCode) +
    (action.hashCode) +
    (proto.hashCode) +
    (port == null ? 0 : port!.hashCode) +
    (source_ == null ? 0 : source_!.hashCode) +
    (dest == null ? 0 : dest!.hashCode) +
    (comment == null ? 0 : comment!.hashCode);

  @override
  String toString() => 'NetworkFirewallRule[id=$id, direction=$direction, action=$action, proto=$proto, port=$port, source_=$source_, dest=$dest, comment=$comment]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'id'] = this.id;
      json[r'direction'] = this.direction;
      json[r'action'] = this.action;
      json[r'proto'] = this.proto;
    if (this.port != null) {
      json[r'port'] = this.port;
    } else {
      json[r'port'] = null;
    }
    if (this.source_ != null) {
      json[r'source'] = this.source_;
    } else {
      json[r'source'] = null;
    }
    if (this.dest != null) {
      json[r'dest'] = this.dest;
    } else {
      json[r'dest'] = null;
    }
    if (this.comment != null) {
      json[r'comment'] = this.comment;
    } else {
      json[r'comment'] = null;
    }
    return json;
  }

  /// Returns a new [NetworkFirewallRule] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static NetworkFirewallRule? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'id'), 'Required key "NetworkFirewallRule[id]" is missing from JSON.');
        assert(json[r'id'] != null, 'Required key "NetworkFirewallRule[id]" has a null value in JSON.');
        assert(json.containsKey(r'direction'), 'Required key "NetworkFirewallRule[direction]" is missing from JSON.');
        assert(json[r'direction'] != null, 'Required key "NetworkFirewallRule[direction]" has a null value in JSON.');
        assert(json.containsKey(r'action'), 'Required key "NetworkFirewallRule[action]" is missing from JSON.');
        assert(json[r'action'] != null, 'Required key "NetworkFirewallRule[action]" has a null value in JSON.');
        assert(json.containsKey(r'proto'), 'Required key "NetworkFirewallRule[proto]" is missing from JSON.');
        assert(json[r'proto'] != null, 'Required key "NetworkFirewallRule[proto]" has a null value in JSON.');
        return true;
      }());

      return NetworkFirewallRule(
        id: mapValueOfType<String>(json, r'id')!,
        direction: NetworkFirewallRuleDirectionEnum.fromJson(json[r'direction'])!,
        action: NetworkFirewallRuleActionEnum.fromJson(json[r'action'])!,
        proto: NetworkFirewallRuleProtoEnum.fromJson(json[r'proto'])!,
        port: mapValueOfType<String>(json, r'port'),
        source_: mapValueOfType<String>(json, r'source'),
        dest: mapValueOfType<String>(json, r'dest'),
        comment: mapValueOfType<String>(json, r'comment'),
      );
    }
    return null;
  }

  static List<NetworkFirewallRule> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <NetworkFirewallRule>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = NetworkFirewallRule.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, NetworkFirewallRule> mapFromJson(dynamic json) {
    final map = <String, NetworkFirewallRule>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = NetworkFirewallRule.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of NetworkFirewallRule-objects as value to a dart map
  static Map<String, List<NetworkFirewallRule>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<NetworkFirewallRule>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = NetworkFirewallRule.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'id',
    'direction',
    'action',
    'proto',
  };
}


enum NetworkFirewallRuleDirectionEnum {
  in_._(r'in'),
  out_._(r'out'),
  ;

  /// Instantiate a new enum with the provided value.
  const NetworkFirewallRuleDirectionEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [NetworkFirewallRuleDirectionEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static NetworkFirewallRuleDirectionEnum? fromJson(dynamic value) => NetworkFirewallRuleDirectionEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [NetworkFirewallRuleDirectionEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<NetworkFirewallRuleDirectionEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <NetworkFirewallRuleDirectionEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = NetworkFirewallRuleDirectionEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [NetworkFirewallRuleDirectionEnum] to String,
/// and [decode] dynamic data back to [NetworkFirewallRuleDirectionEnum].
class NetworkFirewallRuleDirectionEnumTypeTransformer {
  factory NetworkFirewallRuleDirectionEnumTypeTransformer() => _instance ??= const NetworkFirewallRuleDirectionEnumTypeTransformer._();

  const NetworkFirewallRuleDirectionEnumTypeTransformer._();

  String encode(NetworkFirewallRuleDirectionEnum data) => data._value;

  /// Returns the instance of [NetworkFirewallRuleDirectionEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  NetworkFirewallRuleDirectionEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is NetworkFirewallRuleDirectionEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'in': return NetworkFirewallRuleDirectionEnum.in_;
        case r'out': return NetworkFirewallRuleDirectionEnum.out_;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static NetworkFirewallRuleDirectionEnumTypeTransformer? _instance;
}



enum NetworkFirewallRuleActionEnum {
  accept._(r'accept'),
  drop._(r'drop'),
  reject._(r'reject'),
  ;

  /// Instantiate a new enum with the provided value.
  const NetworkFirewallRuleActionEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [NetworkFirewallRuleActionEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static NetworkFirewallRuleActionEnum? fromJson(dynamic value) => NetworkFirewallRuleActionEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [NetworkFirewallRuleActionEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<NetworkFirewallRuleActionEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <NetworkFirewallRuleActionEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = NetworkFirewallRuleActionEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [NetworkFirewallRuleActionEnum] to String,
/// and [decode] dynamic data back to [NetworkFirewallRuleActionEnum].
class NetworkFirewallRuleActionEnumTypeTransformer {
  factory NetworkFirewallRuleActionEnumTypeTransformer() => _instance ??= const NetworkFirewallRuleActionEnumTypeTransformer._();

  const NetworkFirewallRuleActionEnumTypeTransformer._();

  String encode(NetworkFirewallRuleActionEnum data) => data._value;

  /// Returns the instance of [NetworkFirewallRuleActionEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  NetworkFirewallRuleActionEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is NetworkFirewallRuleActionEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'accept': return NetworkFirewallRuleActionEnum.accept;
        case r'drop': return NetworkFirewallRuleActionEnum.drop;
        case r'reject': return NetworkFirewallRuleActionEnum.reject;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static NetworkFirewallRuleActionEnumTypeTransformer? _instance;
}



enum NetworkFirewallRuleProtoEnum {
  tcp._(r'tcp'),
  udp._(r'udp'),
  any._(r'any'),
  ;

  /// Instantiate a new enum with the provided value.
  const NetworkFirewallRuleProtoEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [NetworkFirewallRuleProtoEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static NetworkFirewallRuleProtoEnum? fromJson(dynamic value) => NetworkFirewallRuleProtoEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [NetworkFirewallRuleProtoEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<NetworkFirewallRuleProtoEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <NetworkFirewallRuleProtoEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = NetworkFirewallRuleProtoEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [NetworkFirewallRuleProtoEnum] to String,
/// and [decode] dynamic data back to [NetworkFirewallRuleProtoEnum].
class NetworkFirewallRuleProtoEnumTypeTransformer {
  factory NetworkFirewallRuleProtoEnumTypeTransformer() => _instance ??= const NetworkFirewallRuleProtoEnumTypeTransformer._();

  const NetworkFirewallRuleProtoEnumTypeTransformer._();

  String encode(NetworkFirewallRuleProtoEnum data) => data._value;

  /// Returns the instance of [NetworkFirewallRuleProtoEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  NetworkFirewallRuleProtoEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is NetworkFirewallRuleProtoEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'tcp': return NetworkFirewallRuleProtoEnum.tcp;
        case r'udp': return NetworkFirewallRuleProtoEnum.udp;
        case r'any': return NetworkFirewallRuleProtoEnum.any;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static NetworkFirewallRuleProtoEnumTypeTransformer? _instance;
}
