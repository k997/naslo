//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class NetworkObservation {
  /// Returns a new [NetworkObservation] instance.
  NetworkObservation({
    this.links = const [],
    this.routes = const [],
    required this.coverage,
    this.sourceErrs = const {},
    required this.observedAt,
    required this.haveLinkDetail,
    required this.haveNetworkd,
  });

  List<NetworkLink> links;

  List<NetworkRoute> routes;

  String coverage;

  Map<String, String> sourceErrs;

  String observedAt;

  /// 本轮 ip -d link 明细观察是否成功;与设备类型和 Bond/VLAN/Bridge 意图的域证据位一致。
  bool haveLinkDetail;

  /// 本轮 networkctl 观察是否成功;与 DHCP 意图的域证据位一致。
  bool haveNetworkd;

  @override
  bool operator ==(Object other) => identical(this, other) || other is NetworkObservation &&
    _deepEquality.equals(other.links, links) &&
    _deepEquality.equals(other.routes, routes) &&
    other.coverage == coverage &&
    _deepEquality.equals(other.sourceErrs, sourceErrs) &&
    other.observedAt == observedAt &&
    other.haveLinkDetail == haveLinkDetail &&
    other.haveNetworkd == haveNetworkd;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (links.hashCode) +
    (routes.hashCode) +
    (coverage.hashCode) +
    (sourceErrs.hashCode) +
    (observedAt.hashCode) +
    (haveLinkDetail.hashCode) +
    (haveNetworkd.hashCode);

  @override
  String toString() => 'NetworkObservation[links=$links, routes=$routes, coverage=$coverage, sourceErrs=$sourceErrs, observedAt=$observedAt, haveLinkDetail=$haveLinkDetail, haveNetworkd=$haveNetworkd]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'links'] = this.links;
      json[r'routes'] = this.routes;
      json[r'coverage'] = this.coverage;
      json[r'sourceErrs'] = this.sourceErrs;
      json[r'observedAt'] = this.observedAt;
      json[r'haveLinkDetail'] = this.haveLinkDetail;
      json[r'haveNetworkd'] = this.haveNetworkd;
    return json;
  }

  /// Returns a new [NetworkObservation] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static NetworkObservation? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'links'), 'Required key "NetworkObservation[links]" is missing from JSON.');
        assert(json[r'links'] != null, 'Required key "NetworkObservation[links]" has a null value in JSON.');
        assert(json.containsKey(r'routes'), 'Required key "NetworkObservation[routes]" is missing from JSON.');
        assert(json[r'routes'] != null, 'Required key "NetworkObservation[routes]" has a null value in JSON.');
        assert(json.containsKey(r'coverage'), 'Required key "NetworkObservation[coverage]" is missing from JSON.');
        assert(json[r'coverage'] != null, 'Required key "NetworkObservation[coverage]" has a null value in JSON.');
        assert(json.containsKey(r'observedAt'), 'Required key "NetworkObservation[observedAt]" is missing from JSON.');
        assert(json[r'observedAt'] != null, 'Required key "NetworkObservation[observedAt]" has a null value in JSON.');
        assert(json.containsKey(r'haveLinkDetail'), 'Required key "NetworkObservation[haveLinkDetail]" is missing from JSON.');
        assert(json[r'haveLinkDetail'] != null, 'Required key "NetworkObservation[haveLinkDetail]" has a null value in JSON.');
        assert(json.containsKey(r'haveNetworkd'), 'Required key "NetworkObservation[haveNetworkd]" is missing from JSON.');
        assert(json[r'haveNetworkd'] != null, 'Required key "NetworkObservation[haveNetworkd]" has a null value in JSON.');
        return true;
      }());

      return NetworkObservation(
        links: NetworkLink.listFromJson(json[r'links']),
        routes: NetworkRoute.listFromJson(json[r'routes']),
        coverage: mapValueOfType<String>(json, r'coverage')!,
        sourceErrs: mapCastOfType<String, String>(json, r'sourceErrs') ?? const {},
        observedAt: mapValueOfType<String>(json, r'observedAt')!,
        haveLinkDetail: mapValueOfType<bool>(json, r'haveLinkDetail')!,
        haveNetworkd: mapValueOfType<bool>(json, r'haveNetworkd')!,
      );
    }
    return null;
  }

  static List<NetworkObservation> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <NetworkObservation>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = NetworkObservation.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, NetworkObservation> mapFromJson(dynamic json) {
    final map = <String, NetworkObservation>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = NetworkObservation.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of NetworkObservation-objects as value to a dart map
  static Map<String, List<NetworkObservation>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<NetworkObservation>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = NetworkObservation.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'links',
    'routes',
    'coverage',
    'observedAt',
    'haveLinkDetail',
    'haveNetworkd',
  };
}
