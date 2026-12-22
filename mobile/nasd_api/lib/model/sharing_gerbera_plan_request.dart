//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SharingGerberaPlanRequest {
  /// Returns a new [SharingGerberaPlanRequest] instance.
  SharingGerberaPlanRequest({
    this.expectedPlanDigest,
    required this.friendlyName,
    required this.port,
    this.ip,
    required this.image,
    this.sources = const [],
  });

  /// 基线缝(调用方最后读回的落盘 digest;空 = 首落盘)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? expectedPlanDigest;

  /// SSDP friendlyName(实测 = config <name> 穿到线上)
  String friendlyName;

  /// Minimum value: 49152
  /// Maximum value: 65535
  int port;

  /// 接口绑定(实机 <ip>127.0.0.1</ip> → interface lo、LAN 不可达;缺席 = 后端缺省)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? ip;

  /// 镜像引用,只接受 digest 钉版形态 gerbera/gerbera@sha256:<64hex>(浮动 tag 是供应链谎言,typed 拒绝)
  String image;

  List<SharingGerberaSource> sources;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SharingGerberaPlanRequest &&
    other.expectedPlanDigest == expectedPlanDigest &&
    other.friendlyName == friendlyName &&
    other.port == port &&
    other.ip == ip &&
    other.image == image &&
    _deepEquality.equals(other.sources, sources);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (expectedPlanDigest == null ? 0 : expectedPlanDigest!.hashCode) +
    (friendlyName.hashCode) +
    (port.hashCode) +
    (ip == null ? 0 : ip!.hashCode) +
    (image.hashCode) +
    (sources.hashCode);

  @override
  String toString() => 'SharingGerberaPlanRequest[expectedPlanDigest=$expectedPlanDigest, friendlyName=$friendlyName, port=$port, ip=$ip, image=$image, sources=$sources]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
    if (this.expectedPlanDigest != null) {
      json[r'expectedPlanDigest'] = this.expectedPlanDigest;
    } else {
      json[r'expectedPlanDigest'] = null;
    }
      json[r'friendlyName'] = this.friendlyName;
      json[r'port'] = this.port;
    if (this.ip != null) {
      json[r'ip'] = this.ip;
    } else {
      json[r'ip'] = null;
    }
      json[r'image'] = this.image;
      json[r'sources'] = this.sources;
    return json;
  }

  /// Returns a new [SharingGerberaPlanRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SharingGerberaPlanRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'friendlyName'), 'Required key "SharingGerberaPlanRequest[friendlyName]" is missing from JSON.');
        assert(json[r'friendlyName'] != null, 'Required key "SharingGerberaPlanRequest[friendlyName]" has a null value in JSON.');
        assert(json.containsKey(r'port'), 'Required key "SharingGerberaPlanRequest[port]" is missing from JSON.');
        assert(json[r'port'] != null, 'Required key "SharingGerberaPlanRequest[port]" has a null value in JSON.');
        assert(json.containsKey(r'image'), 'Required key "SharingGerberaPlanRequest[image]" is missing from JSON.');
        assert(json[r'image'] != null, 'Required key "SharingGerberaPlanRequest[image]" has a null value in JSON.');
        return true;
      }());

      return SharingGerberaPlanRequest(
        expectedPlanDigest: mapValueOfType<String>(json, r'expectedPlanDigest'),
        friendlyName: mapValueOfType<String>(json, r'friendlyName')!,
        port: mapValueOfType<int>(json, r'port')!,
        ip: mapValueOfType<String>(json, r'ip'),
        image: mapValueOfType<String>(json, r'image')!,
        sources: SharingGerberaSource.listFromJson(json[r'sources']),
      );
    }
    return null;
  }

  static List<SharingGerberaPlanRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingGerberaPlanRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingGerberaPlanRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SharingGerberaPlanRequest> mapFromJson(dynamic json) {
    final map = <String, SharingGerberaPlanRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SharingGerberaPlanRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SharingGerberaPlanRequest-objects as value to a dart map
  static Map<String, List<SharingGerberaPlanRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SharingGerberaPlanRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SharingGerberaPlanRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'friendlyName',
    'port',
    'image',
  };
}
