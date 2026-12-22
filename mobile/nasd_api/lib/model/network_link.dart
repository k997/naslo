//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class NetworkLink {
  /// Returns a new [NetworkLink] instance.
  NetworkLink({
    required this.index,
    required this.name,
    this.flags = const [],
    required this.state,
    required this.mtu,
    this.master,
    this.linkKind,
    this.mac,
    this.altNames = const [],
    this.devKind,
    this.detail,
    this.addresses = const [],
  });

  int index;

  String name;

  List<String> flags;

  String state;

  int mtu;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? master;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? linkKind;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? mac;

  List<String> altNames;

  /// 设备类型词(ip -d link 明细面;bond/vlan/bridge/dummy/veth…;明细面缺席如实缺字段)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? devKind;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  NetworkLinkDetail? detail;

  List<NetworkAddress> addresses;

  @override
  bool operator ==(Object other) => identical(this, other) || other is NetworkLink &&
    other.index == index &&
    other.name == name &&
    _deepEquality.equals(other.flags, flags) &&
    other.state == state &&
    other.mtu == mtu &&
    other.master == master &&
    other.linkKind == linkKind &&
    other.mac == mac &&
    _deepEquality.equals(other.altNames, altNames) &&
    other.devKind == devKind &&
    other.detail == detail &&
    _deepEquality.equals(other.addresses, addresses);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (index.hashCode) +
    (name.hashCode) +
    (flags.hashCode) +
    (state.hashCode) +
    (mtu.hashCode) +
    (master == null ? 0 : master!.hashCode) +
    (linkKind == null ? 0 : linkKind!.hashCode) +
    (mac == null ? 0 : mac!.hashCode) +
    (altNames.hashCode) +
    (devKind == null ? 0 : devKind!.hashCode) +
    (detail == null ? 0 : detail!.hashCode) +
    (addresses.hashCode);

  @override
  String toString() => 'NetworkLink[index=$index, name=$name, flags=$flags, state=$state, mtu=$mtu, master=$master, linkKind=$linkKind, mac=$mac, altNames=$altNames, devKind=$devKind, detail=$detail, addresses=$addresses]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'index'] = this.index;
      json[r'name'] = this.name;
      json[r'flags'] = this.flags;
      json[r'state'] = this.state;
      json[r'mtu'] = this.mtu;
    if (this.master != null) {
      json[r'master'] = this.master;
    } else {
      json[r'master'] = null;
    }
    if (this.linkKind != null) {
      json[r'linkKind'] = this.linkKind;
    } else {
      json[r'linkKind'] = null;
    }
    if (this.mac != null) {
      json[r'mac'] = this.mac;
    } else {
      json[r'mac'] = null;
    }
      json[r'altNames'] = this.altNames;
    if (this.devKind != null) {
      json[r'devKind'] = this.devKind;
    } else {
      json[r'devKind'] = null;
    }
    if (this.detail != null) {
      json[r'detail'] = this.detail;
    } else {
      json[r'detail'] = null;
    }
      json[r'addresses'] = this.addresses;
    return json;
  }

  /// Returns a new [NetworkLink] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static NetworkLink? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'index'), 'Required key "NetworkLink[index]" is missing from JSON.');
        assert(json[r'index'] != null, 'Required key "NetworkLink[index]" has a null value in JSON.');
        assert(json.containsKey(r'name'), 'Required key "NetworkLink[name]" is missing from JSON.');
        assert(json[r'name'] != null, 'Required key "NetworkLink[name]" has a null value in JSON.');
        assert(json.containsKey(r'flags'), 'Required key "NetworkLink[flags]" is missing from JSON.');
        assert(json[r'flags'] != null, 'Required key "NetworkLink[flags]" has a null value in JSON.');
        assert(json.containsKey(r'state'), 'Required key "NetworkLink[state]" is missing from JSON.');
        assert(json[r'state'] != null, 'Required key "NetworkLink[state]" has a null value in JSON.');
        assert(json.containsKey(r'mtu'), 'Required key "NetworkLink[mtu]" is missing from JSON.');
        assert(json[r'mtu'] != null, 'Required key "NetworkLink[mtu]" has a null value in JSON.');
        assert(json.containsKey(r'addresses'), 'Required key "NetworkLink[addresses]" is missing from JSON.');
        assert(json[r'addresses'] != null, 'Required key "NetworkLink[addresses]" has a null value in JSON.');
        return true;
      }());

      return NetworkLink(
        index: mapValueOfType<int>(json, r'index')!,
        name: mapValueOfType<String>(json, r'name')!,
        flags: json[r'flags'] is Iterable
            ? (json[r'flags'] as Iterable).cast<String>().toList(growable: false)
            : const [],
        state: mapValueOfType<String>(json, r'state')!,
        mtu: mapValueOfType<int>(json, r'mtu')!,
        master: mapValueOfType<String>(json, r'master'),
        linkKind: mapValueOfType<String>(json, r'linkKind'),
        mac: mapValueOfType<String>(json, r'mac'),
        altNames: json[r'altNames'] is Iterable
            ? (json[r'altNames'] as Iterable).cast<String>().toList(growable: false)
            : const [],
        devKind: mapValueOfType<String>(json, r'devKind'),
        detail: NetworkLinkDetail.fromJson(json[r'detail']),
        addresses: NetworkAddress.listFromJson(json[r'addresses']),
      );
    }
    return null;
  }

  static List<NetworkLink> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <NetworkLink>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = NetworkLink.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, NetworkLink> mapFromJson(dynamic json) {
    final map = <String, NetworkLink>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = NetworkLink.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of NetworkLink-objects as value to a dart map
  static Map<String, List<NetworkLink>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<NetworkLink>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = NetworkLink.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'index',
    'name',
    'flags',
    'state',
    'mtu',
    'addresses',
  };
}
