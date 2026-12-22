//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class NetworkIntentSpec {
  /// Returns a new [NetworkIntentSpec] instance.
  NetworkIntentSpec({
    required this.kind,
    this.link,
    this.addr,
    this.dst,
    this.via,
    this.dev,
    this.metric,
    this.mode,
    this.miimon,
    this.parent,
    this.vlanId,
    this.stp,
    this.mtu,
    this.ruleId,
    this.rule,
  });

  NetworkIntentSpecKindEnum kind;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? link;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? addr;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? dst;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? via;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? dev;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? metric;

  /// bond-create 的 bonding 模式(缺省内核 balance-rr)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? mode;

  /// bond-create 的 MII 监测间隔 ms(0=内核缺省)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? miimon;

  /// vlan-create 的母口 / link-master 的目标主设备
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? parent;

  /// vlan-create 的 VLAN ID(1..4094)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? vlanId;

  /// bridge-create 的 STP 开关(缺省 off)
  NetworkIntentSpecStpEnum? stp;

  /// mtu-set 的数值轴(1..2147483647,词法界 INT_MAX 实机钉定;设备类型专属的内核 minmtu/maxmtu 越界是执行后重观察如实回答的失败终态,不在提交面预判)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? mtu;

  /// fw-rule-del 的寻址轴(规则 ID,即 nft comment 凭证 naslo:<id> 的后缀;词形 [a-z0-9-])
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? ruleId;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  NetworkFirewallRule? rule;

  @override
  bool operator ==(Object other) => identical(this, other) || other is NetworkIntentSpec &&
    other.kind == kind &&
    other.link == link &&
    other.addr == addr &&
    other.dst == dst &&
    other.via == via &&
    other.dev == dev &&
    other.metric == metric &&
    other.mode == mode &&
    other.miimon == miimon &&
    other.parent == parent &&
    other.vlanId == vlanId &&
    other.stp == stp &&
    other.mtu == mtu &&
    other.ruleId == ruleId &&
    other.rule == rule;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (kind.hashCode) +
    (link == null ? 0 : link!.hashCode) +
    (addr == null ? 0 : addr!.hashCode) +
    (dst == null ? 0 : dst!.hashCode) +
    (via == null ? 0 : via!.hashCode) +
    (dev == null ? 0 : dev!.hashCode) +
    (metric == null ? 0 : metric!.hashCode) +
    (mode == null ? 0 : mode!.hashCode) +
    (miimon == null ? 0 : miimon!.hashCode) +
    (parent == null ? 0 : parent!.hashCode) +
    (vlanId == null ? 0 : vlanId!.hashCode) +
    (stp == null ? 0 : stp!.hashCode) +
    (mtu == null ? 0 : mtu!.hashCode) +
    (ruleId == null ? 0 : ruleId!.hashCode) +
    (rule == null ? 0 : rule!.hashCode);

  @override
  String toString() => 'NetworkIntentSpec[kind=$kind, link=$link, addr=$addr, dst=$dst, via=$via, dev=$dev, metric=$metric, mode=$mode, miimon=$miimon, parent=$parent, vlanId=$vlanId, stp=$stp, mtu=$mtu, ruleId=$ruleId, rule=$rule]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'kind'] = this.kind;
    if (this.link != null) {
      json[r'link'] = this.link;
    } else {
      json[r'link'] = null;
    }
    if (this.addr != null) {
      json[r'addr'] = this.addr;
    } else {
      json[r'addr'] = null;
    }
    if (this.dst != null) {
      json[r'dst'] = this.dst;
    } else {
      json[r'dst'] = null;
    }
    if (this.via != null) {
      json[r'via'] = this.via;
    } else {
      json[r'via'] = null;
    }
    if (this.dev != null) {
      json[r'dev'] = this.dev;
    } else {
      json[r'dev'] = null;
    }
    if (this.metric != null) {
      json[r'metric'] = this.metric;
    } else {
      json[r'metric'] = null;
    }
    if (this.mode != null) {
      json[r'mode'] = this.mode;
    } else {
      json[r'mode'] = null;
    }
    if (this.miimon != null) {
      json[r'miimon'] = this.miimon;
    } else {
      json[r'miimon'] = null;
    }
    if (this.parent != null) {
      json[r'parent'] = this.parent;
    } else {
      json[r'parent'] = null;
    }
    if (this.vlanId != null) {
      json[r'vlanId'] = this.vlanId;
    } else {
      json[r'vlanId'] = null;
    }
    if (this.stp != null) {
      json[r'stp'] = this.stp;
    } else {
      json[r'stp'] = null;
    }
    if (this.mtu != null) {
      json[r'mtu'] = this.mtu;
    } else {
      json[r'mtu'] = null;
    }
    if (this.ruleId != null) {
      json[r'ruleId'] = this.ruleId;
    } else {
      json[r'ruleId'] = null;
    }
    if (this.rule != null) {
      json[r'rule'] = this.rule;
    } else {
      json[r'rule'] = null;
    }
    return json;
  }

  /// Returns a new [NetworkIntentSpec] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static NetworkIntentSpec? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'kind'), 'Required key "NetworkIntentSpec[kind]" is missing from JSON.');
        assert(json[r'kind'] != null, 'Required key "NetworkIntentSpec[kind]" has a null value in JSON.');
        return true;
      }());

      return NetworkIntentSpec(
        kind: NetworkIntentSpecKindEnum.fromJson(json[r'kind'])!,
        link: mapValueOfType<String>(json, r'link'),
        addr: mapValueOfType<String>(json, r'addr'),
        dst: mapValueOfType<String>(json, r'dst'),
        via: mapValueOfType<String>(json, r'via'),
        dev: mapValueOfType<String>(json, r'dev'),
        metric: mapValueOfType<int>(json, r'metric'),
        mode: mapValueOfType<String>(json, r'mode'),
        miimon: mapValueOfType<int>(json, r'miimon'),
        parent: mapValueOfType<String>(json, r'parent'),
        vlanId: mapValueOfType<int>(json, r'vlanId'),
        stp: NetworkIntentSpecStpEnum.fromJson(json[r'stp']),
        mtu: mapValueOfType<int>(json, r'mtu'),
        ruleId: mapValueOfType<String>(json, r'ruleId'),
        rule: NetworkFirewallRule.fromJson(json[r'rule']),
      );
    }
    return null;
  }

  static List<NetworkIntentSpec> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <NetworkIntentSpec>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = NetworkIntentSpec.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, NetworkIntentSpec> mapFromJson(dynamic json) {
    final map = <String, NetworkIntentSpec>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = NetworkIntentSpec.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of NetworkIntentSpec-objects as value to a dart map
  static Map<String, List<NetworkIntentSpec>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<NetworkIntentSpec>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = NetworkIntentSpec.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'kind',
  };
}


enum NetworkIntentSpecKindEnum {
  staticAddress._(r'static-address'),
  addressRemove._(r'address-remove'),
  staticRoute._(r'static-route'),
  routeRemove._(r'route-remove'),
  bondCreate._(r'bond-create'),
  vlanCreate._(r'vlan-create'),
  bridgeCreate._(r'bridge-create'),
  linkRemove._(r'link-remove'),
  linkMaster._(r'link-master'),
  linkUnmaster._(r'link-unmaster'),
  bondPrimary._(r'bond-primary'),
  fwRuleAdd._(r'fw-rule-add'),
  fwRuleDel._(r'fw-rule-del'),
  dhcpEnable._(r'dhcp-enable'),
  dhcpDisable._(r'dhcp-disable'),
  mtuSet._(r'mtu-set'),
  ;

  /// Instantiate a new enum with the provided value.
  const NetworkIntentSpecKindEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [NetworkIntentSpecKindEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static NetworkIntentSpecKindEnum? fromJson(dynamic value) => NetworkIntentSpecKindEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [NetworkIntentSpecKindEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<NetworkIntentSpecKindEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <NetworkIntentSpecKindEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = NetworkIntentSpecKindEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [NetworkIntentSpecKindEnum] to String,
/// and [decode] dynamic data back to [NetworkIntentSpecKindEnum].
class NetworkIntentSpecKindEnumTypeTransformer {
  factory NetworkIntentSpecKindEnumTypeTransformer() => _instance ??= const NetworkIntentSpecKindEnumTypeTransformer._();

  const NetworkIntentSpecKindEnumTypeTransformer._();

  String encode(NetworkIntentSpecKindEnum data) => data._value;

  /// Returns the instance of [NetworkIntentSpecKindEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  NetworkIntentSpecKindEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is NetworkIntentSpecKindEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'static-address': return NetworkIntentSpecKindEnum.staticAddress;
        case r'address-remove': return NetworkIntentSpecKindEnum.addressRemove;
        case r'static-route': return NetworkIntentSpecKindEnum.staticRoute;
        case r'route-remove': return NetworkIntentSpecKindEnum.routeRemove;
        case r'bond-create': return NetworkIntentSpecKindEnum.bondCreate;
        case r'vlan-create': return NetworkIntentSpecKindEnum.vlanCreate;
        case r'bridge-create': return NetworkIntentSpecKindEnum.bridgeCreate;
        case r'link-remove': return NetworkIntentSpecKindEnum.linkRemove;
        case r'link-master': return NetworkIntentSpecKindEnum.linkMaster;
        case r'link-unmaster': return NetworkIntentSpecKindEnum.linkUnmaster;
        case r'bond-primary': return NetworkIntentSpecKindEnum.bondPrimary;
        case r'fw-rule-add': return NetworkIntentSpecKindEnum.fwRuleAdd;
        case r'fw-rule-del': return NetworkIntentSpecKindEnum.fwRuleDel;
        case r'dhcp-enable': return NetworkIntentSpecKindEnum.dhcpEnable;
        case r'dhcp-disable': return NetworkIntentSpecKindEnum.dhcpDisable;
        case r'mtu-set': return NetworkIntentSpecKindEnum.mtuSet;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static NetworkIntentSpecKindEnumTypeTransformer? _instance;
}


/// bridge-create 的 STP 开关(缺省 off)
enum NetworkIntentSpecStpEnum {
  true_._(r'true'),
  false_._(r'false'),
  ;

  /// Instantiate a new enum with the provided value.
  const NetworkIntentSpecStpEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [NetworkIntentSpecStpEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static NetworkIntentSpecStpEnum? fromJson(dynamic value) => NetworkIntentSpecStpEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [NetworkIntentSpecStpEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<NetworkIntentSpecStpEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <NetworkIntentSpecStpEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = NetworkIntentSpecStpEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [NetworkIntentSpecStpEnum] to String,
/// and [decode] dynamic data back to [NetworkIntentSpecStpEnum].
class NetworkIntentSpecStpEnumTypeTransformer {
  factory NetworkIntentSpecStpEnumTypeTransformer() => _instance ??= const NetworkIntentSpecStpEnumTypeTransformer._();

  const NetworkIntentSpecStpEnumTypeTransformer._();

  String encode(NetworkIntentSpecStpEnum data) => data._value;

  /// Returns the instance of [NetworkIntentSpecStpEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  NetworkIntentSpecStpEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is NetworkIntentSpecStpEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'true': return NetworkIntentSpecStpEnum.true_;
        case r'false': return NetworkIntentSpecStpEnum.false_;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static NetworkIntentSpecStpEnumTypeTransformer? _instance;
}
