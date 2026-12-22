//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class OfficialJellyfinInstallRequest {
  /// Returns a new [OfficialJellyfinInstallRequest] instance.
  OfficialJellyfinInstallRequest({
    required this.name,
    required this.hostPort,
    this.mediaMounts = const [],
  });

  /// 应用显示名(域词汇:非空、≤127 字节、字符集 [A-Za-z0-9._+-])
  String name;

  /// 宿主发布端口(回环)
  ///
  /// Minimum value: 1
  /// Maximum value: 65535
  int hostPort;

  /// §5.5 媒体挂载声明(naslo-l52m ①,可选;空 = 不挂媒体面。容器内路径由策展包按稳定 ID 纯派生,客户端不能指定挂载点)
  List<OfficialJellyfinInstallRequestMediaMountsInner> mediaMounts;

  @override
  bool operator ==(Object other) => identical(this, other) || other is OfficialJellyfinInstallRequest &&
    other.name == name &&
    other.hostPort == hostPort &&
    _deepEquality.equals(other.mediaMounts, mediaMounts);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (name.hashCode) +
    (hostPort.hashCode) +
    (mediaMounts.hashCode);

  @override
  String toString() => 'OfficialJellyfinInstallRequest[name=$name, hostPort=$hostPort, mediaMounts=$mediaMounts]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'name'] = this.name;
      json[r'hostPort'] = this.hostPort;
      json[r'mediaMounts'] = this.mediaMounts;
    return json;
  }

  /// Returns a new [OfficialJellyfinInstallRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static OfficialJellyfinInstallRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'name'), 'Required key "OfficialJellyfinInstallRequest[name]" is missing from JSON.');
        assert(json[r'name'] != null, 'Required key "OfficialJellyfinInstallRequest[name]" has a null value in JSON.');
        assert(json.containsKey(r'hostPort'), 'Required key "OfficialJellyfinInstallRequest[hostPort]" is missing from JSON.');
        assert(json[r'hostPort'] != null, 'Required key "OfficialJellyfinInstallRequest[hostPort]" has a null value in JSON.');
        return true;
      }());

      return OfficialJellyfinInstallRequest(
        name: mapValueOfType<String>(json, r'name')!,
        hostPort: mapValueOfType<int>(json, r'hostPort')!,
        mediaMounts: OfficialJellyfinInstallRequestMediaMountsInner.listFromJson(json[r'mediaMounts']),
      );
    }
    return null;
  }

  static List<OfficialJellyfinInstallRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <OfficialJellyfinInstallRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = OfficialJellyfinInstallRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, OfficialJellyfinInstallRequest> mapFromJson(dynamic json) {
    final map = <String, OfficialJellyfinInstallRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = OfficialJellyfinInstallRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of OfficialJellyfinInstallRequest-objects as value to a dart map
  static Map<String, List<OfficialJellyfinInstallRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<OfficialJellyfinInstallRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = OfficialJellyfinInstallRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'name',
    'hostPort',
  };
}
