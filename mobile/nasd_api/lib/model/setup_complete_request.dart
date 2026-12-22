//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SetupCompleteRequest {
  /// Returns a new [SetupCompleteRequest] instance.
  SetupCompleteRequest({
    this.applyDefaults,
  });

  /// 一键完成(naslo-7unim):本部署适用但尚未作答的步骤按 DEFAULT 记账,进入同一 defaultApplied 账本;被裁步骤(unavailableSteps) 不是问题,两条路径都不触碰。缺席 = 严格门(未作答的适用步骤 428 并点名)。空 body 仍是 422(需 `{}` 文档)。
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  bool? applyDefaults;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SetupCompleteRequest &&
    other.applyDefaults == applyDefaults;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (applyDefaults == null ? 0 : applyDefaults!.hashCode);

  @override
  String toString() => 'SetupCompleteRequest[applyDefaults=$applyDefaults]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
    if (this.applyDefaults != null) {
      json[r'applyDefaults'] = this.applyDefaults;
    } else {
      json[r'applyDefaults'] = null;
    }
    return json;
  }

  /// Returns a new [SetupCompleteRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SetupCompleteRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        return true;
      }());

      return SetupCompleteRequest(
        applyDefaults: mapValueOfType<bool>(json, r'applyDefaults'),
      );
    }
    return null;
  }

  static List<SetupCompleteRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SetupCompleteRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SetupCompleteRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SetupCompleteRequest> mapFromJson(dynamic json) {
    final map = <String, SetupCompleteRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SetupCompleteRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SetupCompleteRequest-objects as value to a dart map
  static Map<String, List<SetupCompleteRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SetupCompleteRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SetupCompleteRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
  };
}
