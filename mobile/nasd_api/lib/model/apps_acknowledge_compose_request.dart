//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class AppsAcknowledgeComposeRequest {
  /// Returns a new [AppsAcknowledgeComposeRequest] instance.
  AppsAcknowledgeComposeRequest({
    required this.expectedVersion,
    this.acceptSecurityDeviations = false,
  });

  /// If-Match 语义的 CAS 锚(调用方读到的 entityVersion;零行冲突 typed RESOURCE_VERSION_CONFLICT
  int expectedVersion;

  /// 高危安全姿态显式豁免(41uf1 同形状):被接受的基线可能已被外部改成 privileged/敏感 bind 等姿态,基线重置把新声明立为已确认事实,姿态门 与安装同门重过;0v295 网络边界门不豁免(host/external 网络一律拒绝)。
  bool acceptSecurityDeviations;

  @override
  bool operator ==(Object other) => identical(this, other) || other is AppsAcknowledgeComposeRequest &&
    other.expectedVersion == expectedVersion &&
    other.acceptSecurityDeviations == acceptSecurityDeviations;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (expectedVersion.hashCode) +
    (acceptSecurityDeviations.hashCode);

  @override
  String toString() => 'AppsAcknowledgeComposeRequest[expectedVersion=$expectedVersion, acceptSecurityDeviations=$acceptSecurityDeviations]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'expectedVersion'] = this.expectedVersion;
      json[r'acceptSecurityDeviations'] = this.acceptSecurityDeviations;
    return json;
  }

  /// Returns a new [AppsAcknowledgeComposeRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static AppsAcknowledgeComposeRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'expectedVersion'), 'Required key "AppsAcknowledgeComposeRequest[expectedVersion]" is missing from JSON.');
        assert(json[r'expectedVersion'] != null, 'Required key "AppsAcknowledgeComposeRequest[expectedVersion]" has a null value in JSON.');
        return true;
      }());

      return AppsAcknowledgeComposeRequest(
        expectedVersion: mapValueOfType<int>(json, r'expectedVersion')!,
        acceptSecurityDeviations: mapValueOfType<bool>(json, r'acceptSecurityDeviations') ?? false,
      );
    }
    return null;
  }

  static List<AppsAcknowledgeComposeRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <AppsAcknowledgeComposeRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = AppsAcknowledgeComposeRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, AppsAcknowledgeComposeRequest> mapFromJson(dynamic json) {
    final map = <String, AppsAcknowledgeComposeRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = AppsAcknowledgeComposeRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of AppsAcknowledgeComposeRequest-objects as value to a dart map
  static Map<String, List<AppsAcknowledgeComposeRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<AppsAcknowledgeComposeRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = AppsAcknowledgeComposeRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'expectedVersion',
  };
}
