//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class OfficialUpgradeRequest {
  /// Returns a new [OfficialUpgradeRequest] instance.
  OfficialUpgradeRequest({
    required this.hostPort,
    this.mediaMounts = const [],
    this.external_ = const [],
    this.acceptNoRollbackGuarantee,
  });

  /// 宿主发布端口(回环)
  ///
  /// Minimum value: 1
  /// Maximum value: 65535
  int hostPort;

  /// jellyfin 腿的 §5.5 媒体挂载声明(可选;容器内路径由策展包按稳定 ID 派生,客户端不能指定)
  List<OfficialUpgradeRequestMediaMountsInner> mediaMounts;

  /// immich 腿的 §6.2.2 External Library 声明(可选;与 jellyfin 的 mediaMounts 互斥,异族字段按未知字段 422)
  List<OfficialUpgradeRequestExternalInner> external_;

  /// 跨版本升级的独立确认:应用无法证明一致性数据快照时,自动回退保证被拒绝,须显式接受才继续
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  bool? acceptNoRollbackGuarantee;

  @override
  bool operator ==(Object other) => identical(this, other) || other is OfficialUpgradeRequest &&
    other.hostPort == hostPort &&
    _deepEquality.equals(other.mediaMounts, mediaMounts) &&
    _deepEquality.equals(other.external_, external_) &&
    other.acceptNoRollbackGuarantee == acceptNoRollbackGuarantee;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (hostPort.hashCode) +
    (mediaMounts.hashCode) +
    (external_.hashCode) +
    (acceptNoRollbackGuarantee == null ? 0 : acceptNoRollbackGuarantee!.hashCode);

  @override
  String toString() => 'OfficialUpgradeRequest[hostPort=$hostPort, mediaMounts=$mediaMounts, external_=$external_, acceptNoRollbackGuarantee=$acceptNoRollbackGuarantee]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'hostPort'] = this.hostPort;
      json[r'mediaMounts'] = this.mediaMounts;
      json[r'external'] = this.external_;
    if (this.acceptNoRollbackGuarantee != null) {
      json[r'acceptNoRollbackGuarantee'] = this.acceptNoRollbackGuarantee;
    } else {
      json[r'acceptNoRollbackGuarantee'] = null;
    }
    return json;
  }

  /// Returns a new [OfficialUpgradeRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static OfficialUpgradeRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'hostPort'), 'Required key "OfficialUpgradeRequest[hostPort]" is missing from JSON.');
        assert(json[r'hostPort'] != null, 'Required key "OfficialUpgradeRequest[hostPort]" has a null value in JSON.');
        return true;
      }());

      return OfficialUpgradeRequest(
        hostPort: mapValueOfType<int>(json, r'hostPort')!,
        mediaMounts: OfficialUpgradeRequestMediaMountsInner.listFromJson(json[r'mediaMounts']),
        external_: OfficialUpgradeRequestExternalInner.listFromJson(json[r'external']),
        acceptNoRollbackGuarantee: mapValueOfType<bool>(json, r'acceptNoRollbackGuarantee'),
      );
    }
    return null;
  }

  static List<OfficialUpgradeRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <OfficialUpgradeRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = OfficialUpgradeRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, OfficialUpgradeRequest> mapFromJson(dynamic json) {
    final map = <String, OfficialUpgradeRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = OfficialUpgradeRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of OfficialUpgradeRequest-objects as value to a dart map
  static Map<String, List<OfficialUpgradeRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<OfficialUpgradeRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = OfficialUpgradeRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'hostPort',
  };
}
