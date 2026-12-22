//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class OfficialImmichInstallRequest {
  /// Returns a new [OfficialImmichInstallRequest] instance.
  OfficialImmichInstallRequest({
    required this.name,
    required this.hostPort,
    this.external_ = const [],
  });

  String name;

  /// Minimum value: 1
  /// Maximum value: 65535
  int hostPort;

  /// §6.2.2 External Library 声明(naslo-l52m ①,可选;空 = 无 External Library。与 jellyfin 的 mediaMounts 同族,容器内路径由 ExternalTarget 按 ID 派生)
  List<OfficialImmichInstallRequestExternalInner> external_;

  @override
  bool operator ==(Object other) => identical(this, other) || other is OfficialImmichInstallRequest &&
    other.name == name &&
    other.hostPort == hostPort &&
    _deepEquality.equals(other.external_, external_);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (name.hashCode) +
    (hostPort.hashCode) +
    (external_.hashCode);

  @override
  String toString() => 'OfficialImmichInstallRequest[name=$name, hostPort=$hostPort, external_=$external_]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'name'] = this.name;
      json[r'hostPort'] = this.hostPort;
      json[r'external'] = this.external_;
    return json;
  }

  /// Returns a new [OfficialImmichInstallRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static OfficialImmichInstallRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'name'), 'Required key "OfficialImmichInstallRequest[name]" is missing from JSON.');
        assert(json[r'name'] != null, 'Required key "OfficialImmichInstallRequest[name]" has a null value in JSON.');
        assert(json.containsKey(r'hostPort'), 'Required key "OfficialImmichInstallRequest[hostPort]" is missing from JSON.');
        assert(json[r'hostPort'] != null, 'Required key "OfficialImmichInstallRequest[hostPort]" has a null value in JSON.');
        return true;
      }());

      return OfficialImmichInstallRequest(
        name: mapValueOfType<String>(json, r'name')!,
        hostPort: mapValueOfType<int>(json, r'hostPort')!,
        external_: OfficialImmichInstallRequestExternalInner.listFromJson(json[r'external']),
      );
    }
    return null;
  }

  static List<OfficialImmichInstallRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <OfficialImmichInstallRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = OfficialImmichInstallRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, OfficialImmichInstallRequest> mapFromJson(dynamic json) {
    final map = <String, OfficialImmichInstallRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = OfficialImmichInstallRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of OfficialImmichInstallRequest-objects as value to a dart map
  static Map<String, List<OfficialImmichInstallRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<OfficialImmichInstallRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = OfficialImmichInstallRequest.listFromJson(entry.value, growable: growable,);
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
